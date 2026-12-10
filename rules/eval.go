package rules

import (
	"strings"

	"golang.org/x/text/unicode/norm"
)

// ---------- compiled rule language (Rule Language §1.1) ----------

type Cond struct {
	Kind string // leaf | all | any | not
	Fact string
	Op   string
	Val  any
	Kids []*Cond
}

func Leaf(fact, op string, val any) *Cond { return &Cond{Kind: "leaf", Fact: fact, Op: op, Val: val} }

// group builds an all/any node. Nested groups of the same kind are flattened
// and a single surviving child is returned bare, because a one-child and/or is
// just that child. An empty group is kept: all() is true and any() is false.
// The parser says the same thing many ways ("both A and B", "all of these: …",
// "A, B and C"), so trees would otherwise differ only in wrappers.
func group(kind string, k []*Cond) *Cond {
	out := make([]*Cond, 0, len(k))
	for _, c := range k {
		if c == nil {
			continue
		}
		if c.Kind == kind {
			out = append(out, c.Kids...)
			continue
		}
		out = append(out, c)
	}
	if len(out) == 1 {
		return out[0]
	}
	return &Cond{Kind: kind, Kids: out}
}

func All(k ...*Cond) *Cond { return group("all", k) }
func Any(k ...*Cond) *Cond { return group("any", k) }
func Not(k *Cond) *Cond    { return &Cond{Kind: "not", Kids: []*Cond{k}} }

type Then struct {
	Decision string
	Reason   string
	Freeze   bool
}

type Rule struct {
	ID       string
	Priority int64
	Enabled  bool
	Text     string
	When     *Cond
	Then     Then
	Stop     bool
	Warn     string
}

type Ruleset struct {
	Version     string
	DefDecision string
	DefReason   string
	Rules       []*Rule // enabled, sorted by priority then id
	FactNames   []string
}

type Outcome struct {
	Decision string
	Reasons  []string
	Matched  []string
	Freeze   bool
	Reached  bool
}

// ---------- string normalisation for contains_any ----------

// NormText is the spec's "Unicode NFC normalisation and lower-casing".
func NormText(s string) string { return strings.ToLower(norm.NFC.String(s)) }

// ---------- operators (Rule Language §1.4) ----------

func isNum(v any) bool {
	switch v.(type) {
	case int64, float64:
		return true
	}
	return false
}

func numOf(v any) (float64, bool) {
	switch x := v.(type) {
	case int64:
		return float64(x), true
	case float64:
		return x, true
	}
	return 0, false
}

func cmpNum(a, b any) int {
	if ai, ok := a.(int64); ok {
		if bi, ok := b.(int64); ok {
			switch {
			case ai < bi:
				return -1
			case ai > bi:
				return 1
			}
			return 0
		}
	}
	af, _ := numOf(a)
	bf, _ := numOf(b)
	switch {
	case af < bf:
		return -1
	case af > bf:
		return 1
	}
	return 0
}

func isScalar(v any) bool {
	switch v.(type) {
	case string, bool, int64, float64:
		return true
	}
	return false
}

// scalarEq returns (equal, comparable). A type mismatch is not comparable, and
// the spec makes every operator except is_missing false on a type mismatch.
func scalarEq(a, b any) (bool, bool) {
	switch x := a.(type) {
	case string:
		y, ok := b.(string)
		if !ok {
			return false, false
		}
		return x == y, true
	case bool:
		y, ok := b.(bool)
		if !ok {
			return false, false
		}
		return x == y, true
	case int64, float64:
		if !isNum(b) {
			return false, false
		}
		return cmpNum(a, b) == 0, true
	}
	return false, false
}

func evalLeaf(c *Cond, get func(string) (any, bool)) bool {
	v, present := get(c.Fact)
	if c.Op == "is_missing" {
		return !present
	}
	if !present {
		return false
	}
	switch c.Op {
	case "eq":
		eq, ok := scalarEq(v, c.Val)
		return ok && eq
	case "neq":
		eq, ok := scalarEq(v, c.Val)
		return ok && !eq
	case "gt", "gte", "lt", "lte":
		if !isNum(v) || !isNum(c.Val) {
			return false
		}
		r := cmpNum(v, c.Val)
		switch c.Op {
		case "gt":
			return r > 0
		case "gte":
			return r >= 0
		case "lt":
			return r < 0
		}
		return r <= 0
	case "in", "not_in":
		if !isScalar(v) {
			return false
		}
		arr, _ := c.Val.([]any)
		found := false
		comparable := false
		for _, e := range arr {
			eq, ok := scalarEq(v, e)
			if ok {
				comparable = true
				if eq {
					found = true
					break
				}
			}
		}
		// Empty list is defined explicitly: in=false, not_in=true.
		if len(arr) == 0 {
			if c.Op == "in" {
				return false
			}
			return true
		}
		// §1.4: a type mismatch is false for every operator except is_missing,
		// including not_in. If no element is even comparable to the fact, the
		// operator/value does not accept this fact type.
		if !comparable {
			return false
		}
		if c.Op == "in" {
			return found
		}
		return !found
	case "contains_any":
		s, ok := v.(string)
		if !ok {
			return false
		}
		arr, _ := c.Val.([]any)
		ns := NormText(s)
		for _, e := range arr {
			es, ok := e.(string)
			if !ok {
				continue
			}
			if strings.Contains(ns, NormText(es)) {
				return true
			}
		}
		return false
	}
	return false
}

func Eval(c *Cond, get func(string) (any, bool)) bool {
	if c == nil {
		return false
	}
	switch c.Kind {
	case "leaf":
		return evalLeaf(c, get)
	case "all":
		for _, k := range c.Kids {
			if !Eval(k, get) {
				return false
			}
		}
		return true
	case "any":
		for _, k := range c.Kids {
			if Eval(k, get) {
				return true
			}
		}
		return false
	case "not":
		if len(c.Kids) == 0 {
			return true
		}
		return !Eval(c.Kids[0], get)
	}
	return false
}

func CollectFacts(c *Cond, out map[string]bool) {
	if c == nil {
		return
	}
	if c.Kind == "leaf" {
		out[c.Fact] = true
	}
	for _, k := range c.Kids {
		CollectFacts(k, out)
	}
}

// ---------- decision combination ----------

var severity = map[string]int{"APPROVE": 0, "HOLD": 1, "DECLINE": 2}

func (rs *Ruleset) Evaluate(get func(string) (any, bool)) Outcome {
	var matched []*Rule
	for _, r := range rs.Rules {
		if Eval(r.When, get) {
			matched = append(matched, r)
			if r.Stop {
				break
			}
		}
	}
	out := Outcome{Reached: true, Matched: []string{}, Reasons: []string{}}
	if len(matched) == 0 {
		out.Decision = rs.DefDecision
		out.Reasons = []string{rs.DefReason}
		return out
	}
	best := matched[0].Then.Decision
	for _, r := range matched[1:] {
		if severity[r.Then.Decision] > severity[best] {
			best = r.Then.Decision
		}
	}
	out.Decision = best
	seen := map[string]bool{}
	for _, r := range matched {
		out.Matched = append(out.Matched, r.ID)
		// reason_codes come only from matched rules whose decision is the
		// winning rule-engine decision (not from every matched rule).
		if r.Then.Decision != best {
			continue
		}
		if r.Then.Reason != "" && r.Then.Reason != "NONE" && !seen[r.Then.Reason] {
			seen[r.Then.Reason] = true
			out.Reasons = append(out.Reasons, r.Then.Reason)
		}
	}
	if len(out.Reasons) == 0 {
		out.Reasons = []string{"NONE"}
	}
	if len(out.Reasons) > 1 {
		compact := make([]string, 0, len(out.Reasons))
		for _, reason := range out.Reasons {
			if reason != "NONE" {
				compact = append(compact, reason)
			}
		}
		if len(compact) > 0 {
			out.Reasons = compact
		}
	}
	for _, r := range matched {
		if r.Then.Decision == "DECLINE" && r.Then.Freeze {
			out.Freeze = true
		}
	}
	if out.Decision != "DECLINE" {
		out.Freeze = false
	}
	return out
}
