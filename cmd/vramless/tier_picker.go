package main

// The tier picker (Phase 12A): tier → model family → context variant, each
// step able to go back to the one before it. Spot prices and placement scores
// are read once, before the questions, so the arrows stay instant. Trial is
// not a tier to choose: it is the CPU fallback when the GPU quota isn't ready.

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/momoElbn/vramless/internal/awsx"
	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/pricing"
	"github.com/momoElbn/vramless/internal/team"
	"github.com/momoElbn/vramless/internal/ui"
)

// backChoice is the value of a question's "go back" option.
const backChoice = "← back"

// keepChoice is the alternatives list's "keep what I chose" option.
const keepChoice = "← keep my selection"

// availableScore is the Spot placement score (1–10) below which the picker
// offers the combinations with more availability.
const availableScore = 5

// variantInfo is what the picker shows beside a model: its Spot price range
// and its best Spot placement score, read once before the questions.
type variantInfo struct {
	price string // "$1.31–$1.72 an hour"; "" when it could not be read
	score int    // best Spot placement score, 1–10; 0 when unknown
}

// prefetchVariantInfo reads the Spot price and placement score of every
// deployable model, so the picker's questions need no further AWS calls. A
// model whose price or score could not be read simply shows none.
func prefetchVariantInfo(ctx context.Context, clients *awsx.Clients, models []catalog.Model) map[string]variantInfo {
	out := map[string]variantInfo{}
	if clients == nil || clients.EC2 == nil {
		return out
	}
	for _, m := range models {
		var info variantInfo
		if low, high, err := pricing.SpotNow(ctx, clients.EC2, m.InstanceTypes); err == nil && high > 0 {
			info.price = moneyRange(low, high) + " an hour"
		}
		if s, ok, err := awsx.SpotPlacement(ctx, clients.EC2, clients.Region, m.InstanceTypes); err == nil && ok {
			info.score = s.Best
		}
		out[m.ID] = info
	}
	return out
}

// picker is what the questions need to know: the stack they are for, and the
// account, which may have a team.
type picker struct {
	env     cloudEnv
	clients *awsx.Clients
	account string
	cat     *catalog.Catalog
	cfg     *config.Config
	name    string
	stack   config.Stack
	def     string // the model the questions start on, or gpuOffChoice
	alone   bool   // the stack is set up, for one person
}

// gpuPick is what the questions decided.
type gpuPick struct {
	model string // the catalog model's id, or gpuOffChoice for no GPU
	// member is the place reserved on a team; nil on the other tiers, and for
	// a person who keeps the team tier's GPU for themselves.
	member *config.Team
	team   string   // the stack of the team to join; "" for a new one
	gpu    *teamGPU // the team to join
}

// pickGPUModel asks which GPU model to serve: the tier, then the model
// family, then the context variant. The team tier asks instead whether to join
// the account's team, or which model a new one shares, and then which context
// this person reserves. Each question after the tier can go back.
func pickGPUModel(ctx context.Context, u *ui.UI, ask *asker, q picker) (gpuPick, error) {
	cat := q.cat
	info := prefetchVariantInfo(ctx, q.clients, deployableModels(cat))
	defModel, _ := cat.Find(q.def)
	tier := defTier(cat, q.def, defModel)
	next := "" // a tier chosen elsewhere than at the tier question
	for {
		t := next
		next = ""
		if t == "" {
			var err error
			if t, err = chooseTier(ask, cat, tier); err != nil {
				return gpuPick{}, err
			}
		}
		if t == gpuOffChoice {
			return gpuPick{model: gpuOffChoice}, nil
		}
		isTeam := t == string(catalog.TierTeam) && ask.interactive
		if isTeam {
			g, err := findTeam(ctx, q.clients, q.account, q.stack.Region, cat, q.name)
			if err != nil {
				return gpuPick{}, err
			}
			if g != nil {
				member, to, err := joinQuestions(ask, q.env, q.clients, cat, g, q.cfg.Stacks[g.stack].Team, g.stack == q.name, backChoice)
				if err != nil {
					return gpuPick{}, err
				}
				if member == nil {
					if to != backChoice {
						next = to
					}
					continue
				}
				if ok, err := confirmNotice(ask, g.model); err != nil {
					return gpuPick{}, err
				} else if !ok {
					continue
				}
				return gpuPick{model: g.model.ID, member: member, team: g.stack, gpu: g}, nil
			}
		}

		var model string
		var err error
		if isTeam {
			model, err = chooseTeamModel(ask, cat, defModel.ID, info)
		} else {
			model, err = chooseTierModel(ask, cat, catalog.Tier(t), defModel, info)
		}
		if err != nil {
			return gpuPick{}, err
		}
		if model == backChoice {
			continue // back to the tier question
		}
		kept, chosen, err := confirmAvailability(ctx, ask, cat, model, info)
		if err != nil {
			return gpuPick{}, err
		}
		if !kept {
			model = chosen
		}
		m, _ := cat.Find(model)
		if m.Tier == catalog.TierTeam && !isTeam && ask.interactive {
			next = string(catalog.TierTeam) // it has questions of its own
			continue
		}
		ok, err := confirmNotice(ask, m)
		if err != nil {
			return gpuPick{}, err
		}
		if !ok {
			continue // back to the first question, the tier
		}
		if m.Tier != catalog.TierTeam || !ask.interactive {
			return gpuPick{model: model}, nil
		}
		if q.alone && m.ID == defModel.ID {
			// One person's 96 GB GPU from before the team tier isn't shared
			// by pressing Enter.
			share, err := ask.p.Confirm(ctx, fmt.Sprintf("Stack %s is yours alone today. Share its GPU with a team?", q.name), false)
			if err != nil {
				return gpuPick{}, err
			}
			if !share {
				return gpuPick{model: model}, nil
			}
		}
		member, err := askMembership(ask, q.env, team.Fits(nil, "", currentCapacity(m.ID)), config.Team{Context: int(team.Context1M)}, backChoice)
		if err != nil {
			return gpuPick{}, err
		}
		if member == nil {
			next = string(catalog.TierTeam) // back to the team's model
			continue
		}
		return gpuPick{model: model, member: member}, nil
	}
}

// chooseTierModel asks for one of the tier's models: its family, then its
// context variant.
func chooseTierModel(ask *asker, cat *catalog.Catalog, tier catalog.Tier, defModel catalog.Model, info map[string]variantInfo) (string, error) {
	family, err := chooseFamily(ask, cat, tier, defFamily(cat, tier, defModel), info)
	if err != nil || family == backChoice {
		return family, err
	}
	return chooseVariant(ask, cat, tier, family, defVariant(cat, tier, family, defModel), info)
}

// noticeText is a model's notice as init and up show it.
func noticeText(m catalog.Model) string { return "⚠️  " + m.Notice }

// confirmNotice shows the model's notice, when it has one, and asks whether
// to go on. The highlighted answer is no: Enter doesn't accept a license.
// Without someone to ask it goes on; the caller then prints the notice.
func confirmNotice(ask *asker, m catalog.Model) (bool, error) {
	if m.Notice == "" || !ask.interactive {
		return true, nil
	}
	return ask.p.Confirm(ask.ctx, noticeText(m)+"\nDo you still want to proceed?", false)
}

// defTier is the tier the tier question starts on: the stack's model's tier
// when it is a GPU tier that can still be deployed, else the first one.
func defTier(cat *catalog.Catalog, def string, defModel catalog.Model) string {
	if def == gpuOffChoice {
		return gpuOffChoice
	}
	if defModel.Enabled() {
		return string(defModel.Tier)
	}
	for _, t := range catalog.Tiers {
		if tierHasModel(cat, t) {
			return string(t)
		}
	}
	return string(catalog.TierBudget)
}

// defFamily is the family the family question starts on: the stack's model's
// family within the tier, else the tier's first.
func defFamily(cat *catalog.Catalog, tier catalog.Tier, defModel catalog.Model) string {
	if defModel.Enabled() && defModel.Tier == tier && defModel.Family != "" {
		return defModel.Family
	}
	for _, m := range tierModels(cat, tier) {
		if m.Family != "" {
			return m.Family
		}
	}
	return ""
}

// defVariant is the variant the variant question starts on: the stack's model
// when it is one of the tier's variants of the family, else the largest.
func defVariant(cat *catalog.Catalog, tier catalog.Tier, family string, defModel catalog.Model) string {
	variants := familyVariants(cat, tier, family)
	if len(variants) == 0 {
		return ""
	}
	for _, m := range variants {
		if m.ID == defModel.ID || slices.Contains(m.LegacyIDs, defModel.ID) {
			return m.ID
		}
	}
	return variants[0].ID
}

// tierHasModel reports whether the tier has a deployable model.
func tierHasModel(cat *catalog.Catalog, tier catalog.Tier) bool {
	return len(tierModels(cat, tier)) > 0
}

// tierModels are the tier's deployable models, in catalog order.
func tierModels(cat *catalog.Catalog, tier catalog.Tier) []catalog.Model {
	var out []catalog.Model
	for _, m := range cat.Models {
		if m.Tier == tier && m.Enabled() {
			out = append(out, m)
		}
	}
	return out
}

// chooseTier asks which tier: the ones with a deployable model, plus frontier
// only. Trial is left out: it is the CPU fallback, not a choice.
func chooseTier(ask *asker, cat *catalog.Catalog, def string) (string, error) {
	var options []ui.Option
	for _, t := range catalog.Tiers {
		if !tierHasModel(cat, t) {
			continue
		}
		options = append(options, ui.Option{Label: tierTitle(t), Value: string(t)})
	}
	options = append(options, ui.Option{Label: "Frontier only · no GPU, nothing running while you're idle · billed per token", Value: gpuOffChoice})
	if !slices.ContainsFunc(options, func(o ui.Option) bool { return o.Value == def }) {
		def = options[0].Value
	}
	return ask.selectOne("Which tier?", options, def)
}

// tierTitle is a tier's name as the picker shows it.
func tierTitle(t catalog.Tier) string {
	switch t {
	case catalog.TierBudget:
		return "Budget · the cheapest GPU, one session at a time"
	case catalog.TierPremium:
		return "Premium · a faster GPU, more Spot capacity"
	case catalog.TierTeam:
		return "Team · one GPU shared by several people, each with their own context"
	}
	return string(t)
}

// chooseFamily asks which model family within the tier. With one family there
// is nothing to choose, and the question is skipped. The back option is last.
func chooseFamily(ask *asker, cat *catalog.Catalog, tier catalog.Tier, def string, info map[string]variantInfo) (string, error) {
	var families []string
	for _, m := range tierModels(cat, tier) {
		if m.Family != "" && !slices.Contains(families, m.Family) {
			families = append(families, m.Family)
		}
	}
	if len(families) <= 1 {
		if len(families) == 1 {
			return families[0], nil
		}
		return "", fmt.Errorf("no deployable model in the %s tier", tier)
	}
	var options []ui.Option
	for _, f := range families {
		options = append(options, ui.Option{Label: familyLabel(cat, tier, f), Value: f, Note: familyVariants(cat, tier, f)[0].Speed.String()})
	}
	options = append(options, ui.Option{Label: backChoice, Value: backChoice})
	if !slices.ContainsFunc(options, func(o ui.Option) bool { return o.Value == def }) {
		def = families[0]
	}
	return ask.selectOne("Which model?", options, def)
}

// familyLabel names a family and what it runs on, without listing every
// context: the context question asks that.
func familyLabel(cat *catalog.Catalog, tier catalog.Tier, family string) string {
	var quants []string
	for _, m := range tierModels(cat, tier) {
		if m.Family != family {
			continue
		}
		if m.Quant != "" && !slices.Contains(quants, m.Quant) {
			quants = append(quants, m.Quant)
		}
	}
	parts := []string{family}
	if len(quants) > 0 {
		parts = append(parts, strings.Join(quants, ", "))
	}
	return strings.Join(parts, " · ")
}

// chooseVariant asks which context variant of the family. The question is
// asked even with a single variant, so every tier is chosen the same way:
// the highlighted option's Spot price and placement score show in grey
// beneath it, and the arrows move between the variants. The back option is
// last.
func chooseVariant(ask *asker, cat *catalog.Catalog, tier catalog.Tier, family, def string, info map[string]variantInfo) (string, error) {
	variants := familyVariants(cat, tier, family)
	if len(variants) == 0 {
		return "", fmt.Errorf("no deployable model for %s in the %s tier", family, tier)
	}
	var options []ui.Option
	for _, m := range variants {
		options = append(options, ui.Option{Label: variantLabel(m), Value: m.ID, Note: m.Speed.String()})
	}
	options = append(options, ui.Option{Label: backChoice, Value: backChoice})
	if !slices.ContainsFunc(options, func(o ui.Option) bool { return o.Value == def }) {
		def = variants[0].ID
	}
	return ask.selectWithDescription("Which context?", options, def, func(value string) string {
		return variantInfoLine(info[value])
	})
}

// familyVariants are the tier's deployable models of one family, largest
// context first.
func familyVariants(cat *catalog.Catalog, tier catalog.Tier, family string) []catalog.Model {
	var out []catalog.Model
	for _, m := range tierModels(cat, tier) {
		if m.Family == family {
			out = append(out, m)
		}
	}
	slices.SortStableFunc(out, func(a, b catalog.Model) int { return b.Context - a.Context })
	return out
}

// variantLabel names a variant: the model it is a variant of, its context,
// its engine and its quantization — without the model id or the instance
// types, which repeat the tier (chosen at the tier question) and the
// context written right next to them.
func variantLabel(m catalog.Model) string {
	name := m.Family
	if name == "" {
		name = m.ID
	}
	parts := []string{name, m.Variant + " context", m.EngineTitle()}
	if m.Quant != "" {
		parts = append(parts, m.Quant)
	}
	return strings.Join(parts, " · ")
}

// variantInfoLine is the grey line under a highlighted variant: its Spot
// price and placement score, as read from AWS.
func variantInfoLine(i variantInfo) string {
	var parts []string
	if i.price != "" {
		parts = append(parts, "Spot now: "+i.price)
	}
	if i.score > 0 {
		parts = append(parts, fmt.Sprintf("placement score %d out of 10", i.score))
	}
	return strings.Join(parts, " · ")
}

// confirmAvailability warns when the chosen variant's Spot placement score is
// 5 or less, and offers the combinations with more availability. It returns
// whether the choice stands, and the model to serve when it does not.
func confirmAvailability(ctx context.Context, ask *asker, cat *catalog.Catalog, model string, info map[string]variantInfo) (keep bool, chosen string, err error) {
	i, ok := info[model]
	if !ok || i.score == 0 || i.score > availableScore {
		return true, model, nil
	}
	see, err := ask.p.Confirm(ctx, fmt.Sprintf("Spot availability for this choice looks low (placement score %d out of 10). See the combinations with more availability?", i.score), true)
	if err != nil {
		return false, "", err
	}
	if !see {
		return true, model, nil
	}
	chosen, err = chooseAlternative(ask, cat, model, info)
	if err != nil {
		return false, "", err
	}
	if chosen == keepChoice {
		return true, model, nil
	}
	return false, chosen, nil
}

// chooseAlternative lists the deployable models whose Spot placement score is
// at least availableScore, best first, so the person can move to one with
// more availability. It leaves out the current choice. The tier comes first,
// since the alternatives span tiers; the model and its context follow, as
// the context question shows them.
func chooseAlternative(ask *asker, cat *catalog.Catalog, current string, info map[string]variantInfo) (string, error) {
	type alt struct {
		model catalog.Model
		info  variantInfo
	}
	var alts []alt
	for _, t := range catalog.Tiers {
		for _, m := range tierModels(cat, t) {
			if m.ID == current {
				continue
			}
			i := info[m.ID]
			if i.score >= availableScore {
				alts = append(alts, alt{model: m, info: i})
			}
		}
	}
	if len(alts) == 0 {
		return "", fmt.Errorf("no combination has a Spot placement score of %d or more right now", availableScore)
	}
	slices.SortStableFunc(alts, func(a, b alt) int {
		if a.info.score != b.info.score {
			return b.info.score - a.info.score
		}
		if a.info.price != b.info.price {
			return strings.Compare(a.info.price, b.info.price)
		}
		return strings.Compare(a.model.ID, b.model.ID)
	})
	options := make([]ui.Option, 0, len(alts)+1)
	for _, a := range alts {
		options = append(options, ui.Option{Label: fmt.Sprintf("%s · %s", a.model.Tier, variantLabel(a.model)), Value: a.model.ID})
	}
	options = append(options, ui.Option{Label: keepChoice, Value: keepChoice})
	return ask.selectWithDescription("Which combination has more availability?", options, keepChoice, func(value string) string {
		return variantInfoLine(info[value])
	})
}
