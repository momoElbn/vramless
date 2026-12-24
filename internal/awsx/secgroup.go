package awsx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
)

// CheckIPURL answers with the caller's public IPv4.
const CheckIPURL = "https://checkip.amazonaws.com"

// UpdateInterval is how often the gateway checks its public address.
const UpdateInterval = time.Minute

// ingressDescription marks the owner's rule in the console.
const ingressDescription = "HTTPS to vramless-agent from the owner"

// PublicIP asks url (CheckIPURL) for this machine's public IPv4 address.
func PublicIP(ctx context.Context, client *http.Client, url string) (netip.Addr, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return netip.Addr{}, fmt.Errorf("find the public address: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return netip.Addr{}, fmt.Errorf("find the public address: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return netip.Addr{}, fmt.Errorf("find the public address: %s answered HTTP %d", url, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64))
	if err != nil {
		return netip.Addr{}, fmt.Errorf("find the public address: %w", err)
	}
	ip, err := netip.ParseAddr(strings.TrimSpace(string(body)))
	// The rule opens a port to this address, so anything but a public unicast
	// IPv4 is refused.
	if err != nil || !ip.Is4() || !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return netip.Addr{}, fmt.Errorf("find the public address: %s answered %q, not a public IPv4 address", url, strings.TrimSpace(string(body)))
	}
	return ip, nil
}

// SecurityGroup returns the ID of the stack's security group, or an error
// wrapping ErrNotFound.
func SecurityGroup(ctx context.Context, c EC2, stack string) (string, error) {
	name := GroupName(stack)
	out, err := c.DescribeSecurityGroups(ctx, &ec2.DescribeSecurityGroupsInput{Filters: []ec2types.Filter{
		{Name: aws.String("group-name"), Values: []string{name}},
		{Name: aws.String("tag:vramless:stack"), Values: []string{stack}},
	}})
	if err != nil {
		return "", fmt.Errorf("find the security group %s: %w", name, err)
	}
	if len(out.SecurityGroups) == 0 {
		return "", fmt.Errorf("the security group %s: %w", name, ErrNotFound)
	}
	return aws.ToString(out.SecurityGroups[0].GroupId), nil
}

// ownerRules returns the group's inbound IPv4 rules for port 443.
func ownerRules(ctx context.Context, c EC2, group string) ([]ec2types.SecurityGroupRule, error) {
	in := &ec2.DescribeSecurityGroupRulesInput{Filters: []ec2types.Filter{{Name: aws.String("group-id"), Values: []string{group}}}}
	var rules []ec2types.SecurityGroupRule
	for {
		out, err := c.DescribeSecurityGroupRules(ctx, in)
		if err != nil {
			return nil, fmt.Errorf("read the rules of %s: %w", group, err)
		}
		for _, r := range out.SecurityGroupRules {
			if !aws.ToBool(r.IsEgress) && aws.ToString(r.CidrIpv4) != "" &&
				aws.ToInt32(r.FromPort) == 443 && aws.ToInt32(r.ToPort) == 443 {
				rules = append(rules, r)
			}
		}
		if out.NextToken == nil {
			return rules, nil
		}
		in.NextToken = out.NextToken
	}
}

// OwnerCIDRs returns the addresses the group lets in on port 443.
func OwnerCIDRs(ctx context.Context, c EC2, group string) ([]string, error) {
	rules, err := ownerRules(ctx, c, group)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, r := range rules {
		out = append(out, aws.ToString(r.CidrIpv4))
	}
	return out, nil
}

// AllowOnly makes ip/32 the only address the group lets in on port 443: it
// authorizes the new rule first and then revokes the old ones, so the owner is
// never locked out in between. It reports whether anything changed.
func AllowOnly(ctx context.Context, c EC2, group string, ip netip.Addr, tags map[string]string) (changed bool, err error) {
	_, changed, err = AllowAll(ctx, c, group, func(context.Context) ([]netip.Addr, error) { return []netip.Addr{ip}, nil }, tags)
	return changed, err
}

// AllowAll makes the addresses want returns, each as a /32, the only ones the
// group lets in on port 443, the new rules first as in AllowOnly. It returns
// the addresses it added and whether anything changed.
//
// want is called after the rules are read, never before. Several computers
// share a team's group (Phase 12), and each writes its address where want
// reads it before it adds its rule: a rule that was read is then either wanted
// or old, and a teammate who joins meanwhile isn't locked out.
func AllowAll(ctx context.Context, c EC2, group string, want func(context.Context) ([]netip.Addr, error), tags map[string]string) (added []netip.Addr, changed bool, err error) {
	rules, err := ownerRules(ctx, c, group)
	if err != nil {
		return nil, false, err
	}
	addrs, err := want(ctx)
	if err != nil {
		return nil, false, err
	}
	have, wanted := map[string]bool{}, map[string]bool{}
	for _, a := range addrs {
		wanted[netip.PrefixFrom(a, 32).String()] = true
	}
	var stale []string
	for _, r := range rules {
		cidr := aws.ToString(r.CidrIpv4)
		have[cidr] = true
		if !wanted[cidr] {
			stale = append(stale, aws.ToString(r.SecurityGroupRuleId))
		}
	}
	for _, a := range addrs {
		cidr := netip.PrefixFrom(a, 32).String()
		if have[cidr] {
			continue
		}
		have[cidr] = true // two teammates can share an address
		spec := ec2types.TagSpecification{ResourceType: ec2types.ResourceTypeSecurityGroupRule}
		for _, k := range slices.Sorted(maps.Keys(tags)) {
			spec.Tags = append(spec.Tags, ec2types.Tag{Key: aws.String(k), Value: aws.String(tags[k])})
		}
		_, err := c.AuthorizeSecurityGroupIngress(ctx, &ec2.AuthorizeSecurityGroupIngressInput{
			GroupId: aws.String(group),
			IpPermissions: []ec2types.IpPermission{{
				IpProtocol: aws.String("tcp"),
				FromPort:   aws.Int32(443),
				ToPort:     aws.Int32(443),
				IpRanges:   []ec2types.IpRange{{CidrIp: aws.String(cidr), Description: aws.String(ingressDescription)}},
			}},
			TagSpecifications: []ec2types.TagSpecification{spec},
		})
		if err != nil && !hasCode(err, "InvalidPermission.Duplicate") {
			return added, changed, fmt.Errorf("allow %s in %s: %w", cidr, group, err)
		}
		added, changed = append(added, a), true
	}
	if len(stale) > 0 {
		_, err := c.RevokeSecurityGroupIngress(ctx, &ec2.RevokeSecurityGroupIngressInput{
			GroupId:              aws.String(group),
			SecurityGroupRuleIds: stale,
		})
		if err != nil && !hasCode(err, "InvalidSecurityGroupRuleId.NotFound") {
			return added, changed, fmt.Errorf("remove the old address from %s: %w", group, err)
		}
		changed = true
	}
	return added, changed, nil
}

// Updater keeps the security group open to this machine's current public
// address. The gateway runs one.
type Updater struct {
	EC2   EC2
	Stack string
	Tags  map[string]string
	// IP returns the current public address.
	IP     func(context.Context) (netip.Addr, error)
	Logger *slog.Logger
	// Interval between checks; zero means UpdateInterval.
	Interval time.Duration
	// OnChange, when set, is called after the rule was moved to a new
	// address: this machine is on another network.
	OnChange func()
	// Allowed, set on a team stack, returns every address the group lets in,
	// given this machine's: the teammates' too (Phase 12). The rules are then
	// checked every time, not only when this machine's address changes, as
	// other computers change them as well.
	Allowed func(ctx context.Context, own netip.Addr) ([]netip.Addr, error)

	last netip.Addr
}

// Sync checks the address once and updates the rule when it changed since the
// last successful check; with Allowed, it checks the rules each time.
func (u *Updater) Sync(ctx context.Context) error {
	ip, err := u.IP(ctx)
	if err != nil {
		return err
	}
	if ip == u.last && u.Allowed == nil {
		return nil
	}
	group, err := SecurityGroup(ctx, u.EC2, u.Stack)
	if err != nil {
		return err
	}
	added, changed, err := AllowAll(ctx, u.EC2, group, func(ctx context.Context) ([]netip.Addr, error) {
		if u.Allowed == nil {
			return []netip.Addr{ip}, nil
		}
		return u.Allowed(ctx, ip)
	}, u.Tags)
	if err != nil {
		return err
	}
	moved := ip != u.last || slices.Contains(added, ip)
	u.last = ip
	if changed {
		u.Logger.Info("security group updated", slog.String("group", group), slog.String("cidr", ip.String()+"/32"))
		if moved && u.OnChange != nil { // not for a teammate's address
			u.OnChange()
		}
	}
	return nil
}

// Run syncs at once and then every Interval, until ctx ends. A failed check is
// logged once until it succeeds or fails differently.
func (u *Updater) Run(ctx context.Context) {
	interval := u.Interval
	if interval <= 0 {
		interval = UpdateInterval
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	var failure string
	for {
		err := u.Sync(ctx)
		switch {
		case err == nil:
			failure = ""
		case ctx.Err() != nil:
			return
		case errors.Is(err, ErrNotFound): // not deployed: nothing to keep open
		case err.Error() != failure:
			failure = err.Error()
			u.Logger.Warn("update the security group", slog.String("error", failure))
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func isNotFound(err error) bool { return errors.Is(err, ErrNotFound) }
