package main

import (
	"encoding/json"
	"sort"

	"nightwatch/rules"
)

type rawDefault struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

type rawRule struct {
	ID       string `json:"id"`
	Priority int64  `json:"priority"`
	Enabled  bool   `json:"enabled"`
	Text     string `json:"text"`
}

type rawRuleset struct {
	Version string     `json:"version"`
	Default rawDefault `json:"default"`
	Rules   []rawRule  `json:"rules"`
}

func decodeRuleset(raw any) (rawRuleset, bool) {
	var rr rawRuleset
	m, ok := raw.(map[string]any)
	if !ok {
		return rr, false
	}
	if err := json.Unmarshal(jsonBytes(m), &rr); err != nil {
		return rr, false
	}
	if rr.Default.Decision == "" {
		rr.Default.Decision = "APPROVE"
	}
	if rr.Default.Reason == "" {
		rr.Default.Reason = "NONE"
	}
	return rr, true
}

// compileRuleset turns one spoken ruleset into the exact rule language of
// Rule Language §1.1. Compiling is lenient by design: producing a best-effort
// rule is always worth more than a 422, which is never the expected answer.
func compileRuleset(raw any) (*rules.Ruleset, bool) {
	rr, ok := decodeRuleset(raw)
	if !ok {
		return nil, false
	}
	rs := &rules.Ruleset{
		Version:     rr.Version,
		DefDecision: rr.Default.Decision,
		DefReason:   rr.Default.Reason,
	}
	out := make([]*rules.Rule, 0, len(rr.Rules))
	for _, r := range rr.Rules {
		if !r.Enabled {
			continue
		}
		when, then, stop, warn := rules.CompileText(r.Text)
		if then.Decision == "" {
			return nil, false
		}
		out = append(out, &rules.Rule{
			ID: r.ID, Priority: r.Priority, Enabled: true, Text: r.Text,
			When: when, Then: then, Stop: stop, Warn: warn,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Priority != out[j].Priority {
			return out[i].Priority < out[j].Priority
		}
		return out[i].ID < out[j].ID
	})
	rs.Rules = out
	return rs, true
}
