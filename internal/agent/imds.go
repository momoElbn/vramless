package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/feature/ec2/imds"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

// IMDS is what the agent asks the instance metadata service; *imds.Client
// implements it.
type IMDS interface {
	GetMetadata(context.Context, *imds.GetMetadataInput, ...func(*imds.Options)) (*imds.GetMetadataOutput, error)
	GetInstanceIdentityDocument(context.Context, *imds.GetInstanceIdentityDocumentInput, ...func(*imds.Options)) (*imds.GetInstanceIdentityDocumentOutput, error)
}

// Instance is what the agent knows about the machine it runs on.
type Instance struct {
	ID         string
	LaunchTime time.Time
	ASG        string // the Auto Scaling group it belongs to
}

// Identify reads the instance's ID, launch time and group from the metadata
// service. The group's name is one of the instance's tags, which the launch
// template exposes there.
func Identify(ctx context.Context, md IMDS) (Instance, error) {
	doc, err := md.GetInstanceIdentityDocument(ctx, nil)
	if err != nil {
		return Instance{}, fmt.Errorf("instance identity: %w", err)
	}
	asg, err := getMetadata(ctx, md, "tags/instance/aws:autoscaling:groupName")
	if err != nil {
		return Instance{}, fmt.Errorf("the instance's Auto Scaling group: %w", err)
	}
	if doc.InstanceID == "" || doc.PendingTime.IsZero() || asg == "" {
		return Instance{}, errors.New("instance metadata lacks the instance ID, launch time or group")
	}
	return Instance{ID: doc.InstanceID, LaunchTime: doc.PendingTime, ASG: asg}, nil
}

func getMetadata(ctx context.Context, md IMDS, path string) (string, error) {
	out, err := md.GetMetadata(ctx, &imds.GetMetadataInput{Path: path})
	if err != nil {
		return "", err
	}
	defer out.Content.Close()
	b, err := io.ReadAll(io.LimitReader(out.Content, 64<<10))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

// watchSpot polls for the two-minute interruption notice until one comes or
// ctx ends.
func (a *Agent) watchSpot(ctx context.Context) {
	every(ctx, a.spotInterval, func() (done bool) {
		ctx, cancel := context.WithTimeout(ctx, a.spotInterval)
		defer cancel()
		action, err := getMetadata(ctx, a.imds, "spot/instance-action")
		var status *smithyhttp.ResponseError
		switch {
		case errors.As(err, &status) && status.HTTPStatusCode() == http.StatusNotFound:
			return false // no notice
		case err != nil:
			if ctx.Err() == nil {
				a.logger.Warn("check for a Spot notice", slog.String("error", err.Error()))
			}
			return false
		}
		a.life.spotNotice()
		a.logger.Warn("Spot interruption notice: draining", slog.String("action", action))
		return true
	})
}

// every calls f now and then each interval, until f returns true or ctx
// ends.
func every(ctx context.Context, interval time.Duration, f func() (done bool)) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for ctx.Err() == nil && !f() {
		select {
		case <-ctx.Done():
		case <-t.C:
		}
	}
}
