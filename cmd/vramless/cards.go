package main

import (
	"fmt"
	"strings"

	"github.com/momoElbn/vramless/internal/catalog"
	"github.com/momoElbn/vramless/internal/config"
	"github.com/momoElbn/vramless/internal/ui"
)

// upCards are the small boxes `up` opens with in the compact view: the model
// it serves and, when they are on, the frontier models that help it, each
// with what a person needs to see: what it is, what it costs, where it runs.
// Every sentence they leave out is in the plain output and `--verbose`.
func upCards(d deployment) []ui.Card {
	if d.frontierOnly { // no GPU: one card, the model that answers everything
		return []ui.Card{frontierCard("Model", d.frontier.Name, d.via, d.route, d.via != "Bedrock" && d.via != "OpenRouter")}
	}
	cards := []ui.Card{modelCard(d.model)}
	if h := d.hybrid; h != nil {
		cards = append(cards, frontierCard("Plan agent", h.displayName(), h.via, h.route, h.api != nil))
	}
	if d.stack.Fallback != config.FallbackOff {
		cards = append(cards, frontierCard("Fallback", d.frontier.Name, d.via, d.route, false))
	}
	return cards
}

// modelCard names the model, its context and quantization, and its engine.
func modelCard(m catalog.Model) ui.Card {
	lines := []string{m.ID}
	var facts []string
	if m.Context > 0 {
		facts = append(facts, contextLabel(m.Context)+" context")
	}
	if m.Quant != "" {
		facts = append(facts, m.Quant)
	}
	if len(facts) > 0 {
		lines = append(lines, strings.Join(facts, " · "))
	}
	return ui.Card{Title: "Model", Lines: append(lines, m.EngineTitle())}
}

// frontierCard names a frontier model, its price per 1M tokens (the
// catalog's, for Bedrock) and where its requests run.
func frontierCard(title, name, via string, route catalog.Route, ownAPI bool) ui.Card {
	price := "billed per token"
	switch p := route.Prices; {
	case via == "Bedrock" && p.Known():
		price = fmt.Sprintf("$%s / $%s per 1M tokens", perMillion(p.In), perMillion(p.Out))
	case ownAPI:
		price = "your provider's prices"
	}
	where := via
	if via == "Bedrock" {
		if g := geoLabel(route.Geo); g != "" {
			where += " · " + g
		}
	}
	return ui.Card{Title: title, Lines: []string{name, price, where}}
}

// geoLabel says where a Bedrock profile may process requests, in a word.
func geoLabel(g catalog.Geo) string {
	switch g {
	case catalog.GeoCanada:
		return "Canada"
	case catalog.GeoUS:
		return "US"
	case catalog.GeoGlobal:
		return "worldwide"
	}
	return ""
}

// contextLabel writes a context in the units a model card uses: 1M, 256K.
func contextLabel(n int) string {
	switch {
	case n >= 1<<20 && n%(1<<20) == 0:
		return fmt.Sprintf("%dM", n>>20)
	case n >= 1<<10 && n%(1<<10) == 0:
		return fmt.Sprintf("%dK", n>>10)
	}
	return thousands(n)
}
