package rules

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// The parser follows Rule Language §1.7: the desk may word a rule differently
// every time, so nothing here is a sentence template. Facts are recovered from
// meaning (a descriptor matched against the keyword table), numbers and quoted
// strings are protected before any structural work, and boundaries are converted
// to operators before clauses are split.

type special struct {
	op  string
	val any
	raw string
}

type pre struct {
	strs []string
	spec []special
	warn []string
}

func (p *pre) warnf(f string, a ...any) { p.warn = append(p.warn, fmt.Sprintf(f, a...)) }

func ph(i int) string { return "\x02" + strconv.Itoa(i) + "\x02" }

var rePh = regexp.MustCompile("\x02(\\d+)\x02")

func cutPrefix(s, p string) (string, bool) {
	if strings.HasPrefix(s, p) {
		return s[len(p):], true
	}
	return s, false
}

func cutAny(s string, ps ...string) (string, bool) {
	for _, p := range ps {
		if r, ok := cutPrefix(s, p); ok {
			return r, true
		}
	}
	return s, false
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// ---------- preprocessing ----------

var (
	reQuote = regexp.MustCompile(`"([^"]*)"|“([^”]*)”`)
	reParen = regexp.MustCompile(`\([^()]*\)`)

	reBoundAgo = regexp.MustCompile(`(-?\d+)\s*(?:taka|tk|minutes?|mins?|days?|times?|percent|%)?\s*ago\s+or\s+(more|less|fewer)`)
	reBoundOr  = regexp.MustCompile(`(-?\d+)\s*(?:taka|tk|minutes?|mins?|days?|times?|percent|%)?\s+or\s+(more|less|fewer)`)
	reBoundGte = regexp.MustCompile(`(?:at\s+(?:the\s+)?least|no\s+less\s+than)\s+(-?\d+)`)
	reBoundLte = regexp.MustCompile(`(?:at\s+(?:the\s+)?most|no\s+more\s+than)\s+(-?\d+)`)
	reBoundGt  = regexp.MustCompile(`(?:more|greater|higher)\s+than\s+(-?\d+)`)
	reBoundLt  = regexp.MustCompile(`(?:less|fewer|smaller|lower)\s+than\s+(-?\d+)`)

	reOneOf   = regexp.MustCompile(`\b(?:is|are|was|were)\s+(one|none|not\s+one)\s+of(?:\s+these|\s+the\s+following)?\s*:?\s*`)
	reContAny = regexp.MustCompile(`\b(?:contains?|includes?)\s+any\s+of(?:\s+these|\s+the\s+following)?(?:,?\s+ignoring\s+case)?\s*:?\s*`)
	reEmptyOf = regexp.MustCompile(`\b(?:is|are|was|were)\s+(one|none|not\s+one)\s+of\s+an\s+empty\s+(?:list|group)(?:\s+of\s+values)?[^,.;]*`)
	reEmptyCn = regexp.MustCompile(`\b(?:contains?|includes?)\s+any\s+of(?:\s+these|\s+the\s+following)?(?:,?\s+ignoring\s+case)?\s*:?\s+an\s+empty\s+(?:list|group)(?:\s+of\s+values)?[^,.;]*`)

	reRange = regexp.MustCompile(`\b(\d{2})-(\d{2})\b`)
	rePlus  = regexp.MustCompile(`\b(\d{2})\+`)

	// §1.7 says an empty group "as one, with what it gives": the trailing
	// "which is never true" / "which is always true" is commentary, not a
	// condition.
	reWhich = regexp.MustCompile(`\b,?\s*which\s+is\s+(?:never|always|exactly)?\s*(?:true|false)\b`)

	reMisOrNull = regexp.MustCompile(`\b(is|are|was|were)\s+(?:(?:missing|absent)\s+or\s+null|null\s+or\s+(?:missing|absent))\b`)
)

func (p *pre) addSpecial(op string, val any, raw string) string {
	p.spec = append(p.spec, special{op: op, val: val, raw: raw})
	return ph(len(p.spec) - 1)
}

func (p *pre) boundaries(s string) string {
	add := func(re *regexp.Regexp, pick func(sub []string) (string, int64)) string {
		return re.ReplaceAllStringFunc(s, func(m string) string {
			sub := re.FindStringSubmatch(m)
			if sub == nil {
				return m
			}
			op, n := pick(sub)
			if op == "" {
				return m
			}
			return p.addSpecial(op, n, m)
		})
	}
	s = add(reBoundAgo, func(sub []string) (string, int64) {
		if sub[2] == "more" {
			return "gte", atoiSafe(sub[1])
		}
		return "lte", atoiSafe(sub[1])
	})
	s = add(reBoundOr, func(sub []string) (string, int64) {
		if sub[2] == "more" {
			return "gte", atoiSafe(sub[1])
		}
		return "lte", atoiSafe(sub[1])
	})
	s = add(reBoundGte, func(sub []string) (string, int64) { return "gte", atoiSafe(sub[1]) })
	s = add(reBoundLte, func(sub []string) (string, int64) { return "lte", atoiSafe(sub[1]) })
	s = add(reBoundGt, func(sub []string) (string, int64) { return "gt", atoiSafe(sub[1]) })
	s = add(reBoundLt, func(sub []string) (string, int64) { return "lt", atoiSafe(sub[1]) })
	return s
}

func atoiSafe(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}

func (p *pre) lists(s string) string {
	for {
		if loc := reEmptyCn.FindStringIndex(s); loc != nil {
			raw := s[loc[0]:loc[1]]
			s = s[:loc[0]] + p.addSpecial("contains_any", []any{}, raw) + s[loc[1]:]
			continue
		}
		if loc := reEmptyOf.FindStringIndex(s); loc != nil {
			sub := reEmptyOf.FindStringSubmatch(s[loc[0]:loc[1]])
			op := "in"
			if sub[1] != "one" {
				op = "not_in"
			}
			s = s[:loc[0]] + p.addSpecial(op, []any{}, s[loc[0]:loc[1]]) + s[loc[1]:]
			continue
		}
		matchStart := -1
		matchEnd := 0
		op := ""
		if m := reOneOf.FindStringIndex(s); m != nil {
			matchStart, matchEnd = m[0], m[1]
			sub := reOneOf.FindStringSubmatch(s[m[0]:m[1]])
			op = "in"
			if sub[1] != "one" {
				op = "not_in"
			}
		} else if m := reContAny.FindStringIndex(s); m != nil {
			matchStart, matchEnd = m[0], m[1]
			op = "contains_any"
		}
		if matchStart < 0 {
			return s
		}
		items, n := p.parseItems(s[matchEnd:])
		if len(items) == 0 {
			return s
		}
		raw := s[matchStart : matchEnd+n]
		s = s[:matchStart] + p.addSpecial(op, items, raw) + s[matchEnd+n:]
	}
}

// parseItems reads a value list, returning the values and the bytes consumed.
func (p *pre) parseItems(s string) ([]any, int) {
	var out []any
	i := 0
	for {
		j := i
		for j < len(s) && s[j] == ' ' {
			j++
		}
		v, n, ok := p.literal(s[j:])
		if !ok {
			break
		}
		out = append(out, v)
		i = j + n
		// separator
		k := i
		for k < len(s) && s[k] == ' ' {
			k++
		}
		sepLen := 0
		if k < len(s) && s[k] == ',' {
			sepLen = 1
			k++
			for k < len(s) && s[k] == ' ' {
				k++
			}
			if strings.HasPrefix(s[k:], "and ") {
				k += 4
			} else if strings.HasPrefix(s[k:], "or ") {
				k += 3
			}
		} else if strings.HasPrefix(s[k:], "and ") {
			sepLen = 4
			k += 4
		} else if strings.HasPrefix(s[k:], "or ") {
			sepLen = 3
			k += 3
		}
		if sepLen == 0 {
			break
		}
		// only continue when another literal follows
		if _, _, ok := p.literal(s[k:]); !ok {
			i = k - sepLen
			break
		}
		i = k
	}
	return out, i
}

var enumVals = []struct{ word, val string }{
	{"point of sale", "POS"}, {"expat families", "EXPAT_FAMILY"}, {"expat family", "EXPAT_FAMILY"},
	{"students", "STUDENT"}, {"student", "STUDENT"}, {"salaried", "SALARIED"},
	{"business", "BUSINESS"}, {"elderly", "ELDERLY"}, {"general", "GENERAL"},
	{"online", "ONLINE"}, {"pos", "POS"}, {"rtgs", "RTGS"}, {"npsb", "NPSB"},
	{"beftn", "BEFTN"}, {"internal", "INTERNAL"}, {"fraud", "FRAUD"}, {"legit", "LEGIT"},
	{"18-25", "18-25"}, {"26-35", "26-35"}, {"36-45", "36-45"}, {"46-59", "46-59"}, {"60+", "60+"},
}

// literal parses one scalar at the start of s.
func (p *pre) literal(s string) (any, int, bool) {
	if m := reStrPh.FindStringSubmatch(s); m != nil {
		i := atoiSafe(m[1])
		if int(i) < len(p.strs) {
			return p.strs[i], len(m[0]), true
		}
		return "", len(m[0]), true
	}
	if m := reTheNum.FindStringSubmatch(s); m != nil {
		return atoiSafe(m[1]), len(m[0]), true
	}
	if m := reTheStr.FindStringSubmatch(s); m != nil {
		i := atoiSafe(m[1])
		v := ""
		if int(i) < len(p.strs) {
			v = p.strs[i]
		}
		return v, len(m[0]), true
	}
	if m := reRange.FindStringSubmatch(s); m != nil {
		return m[1] + "-" + m[2], len(m[0]), true
	}
	if m := rePlus.FindStringSubmatch(s); m != nil {
		return m[1] + "+", len(m[0]), true
	}
	for _, w := range []string{"true", "false", "null"} {
		if strings.HasPrefix(s, w) && (len(s) == len(w) || !isWordByte(s[len(w)])) {
			switch w {
			case "true":
				return true, len(w), true
			case "false":
				return false, len(w), true
			}
			return nil, len(w), true
		}
	}
	if m := reNumLit.FindStringSubmatch(s); m != nil {
		return atoiSafe(m[1]), len(m[0]), true
	}
	for _, e := range enumVals {
		if strings.HasPrefix(s, e.word) && (len(s) == len(e.word) || !isWordByte(s[len(e.word)])) {
			return e.val, len(e.word), true
		}
	}
	return nil, 0, false
}

func isWordByte(c byte) bool {
	return c == '_' || c == '-' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= 0x80
}

var (
	reStrPh  = regexp.MustCompile(`^\x01(\d+)\x01`)
	reTheNum = regexp.MustCompile(`^the number\s+(-?\d+)`)
	reTheStr = regexp.MustCompile(`^the string\s+\x01(\d+)\x01`)
	reNumLit = regexp.MustCompile(`^(-?\d+)\b(?:\s*(?:taka|tk|percent|%|times?|minutes?|days?))?`)
)

func (p *pre) prep(text string) string {
	text = strings.NewReplacer("’", "'", "‘", "'", "\u00a0", " ").Replace(text)
	text = reQuote.ReplaceAllStringFunc(text, func(m string) string {
		sub := reQuote.FindStringSubmatch(m)
		v := sub[1]
		if sub[2] != "" {
			v = sub[2]
		}
		p.strs = append(p.strs, v)
		return "\x01" + strconv.Itoa(len(p.strs)-1) + "\x01"
	})
	text = strings.ToLower(text)
	text = reMisOrNull.ReplaceAllString(text, "$1 missing")
	text = reWhich.ReplaceAllString(text, " ")
	text = p.boundaries(text)
	text = p.lists(text)
	text = reParen.ReplaceAllString(text, " ")
	text = strings.Join(strings.Fields(text), " ")
	return text
}

// ---------- outcomes ----------

var (
	reStop = regexp.MustCompile(`(?:,?\s*(?:and|then)\s+|,\s*)?(?:do not|don't|dont|never)\s+check\s+(?:any\s+)?(?:further|more|other|the\s+remaining)\s+rules`)
	reCont = regexp.MustCompile(`(?:,?\s*(?:and|then)\s+|,\s*)?keep\s+checking\s+(?:the\s+)?rest`)
	reFree = regexp.MustCompile(`(?:,?\s*(?:and|then)\s+|,\s*)?freeze\s+the\s+account`)
	reReas = regexp.MustCompile(`(?:,?\s*(?:and|then)\s+)?(?:as|with)\s+(?:an?\s+)?(account takeover|mule activity|social engineering scam|card testing|dormant reactivation|no fraud reason)\b`)
	reDec  = regexp.MustCompile(`\b(approve|hold|decline)\s+it\b(?:\s+for\s+the\s+analysts)?`)
	reOnce = regexp.MustCompile(`\b(?:once|when|if)\s+(?:that|it|this|the rule|all of that)\s+(?:matches|matched|is met|holds|is true)\b`)
)

var reasonMap = map[string]string{
	"account takeover":        "ACCOUNT_TAKEOVER",
	"mule activity":           "MULE_ACTIVITY",
	"social engineering scam": "SOCIAL_ENGINEERING_SCAM",
	"card testing":            "CARD_TESTING",
	"dormant reactivation":    "DORMANT_REACTIVATION",
	"no fraud reason":         "NONE",
}

func removeSpan(s string, loc []int) string {
	return s[:loc[0]] + " " + s[loc[1]:]
}

func CompileText(text string) (*Cond, Then, bool, string) {
	p := &pre{}
	s := p.prep(text)
	then := Then{Reason: "NONE"}
	stop := false

	if loc := reStop.FindStringIndex(s); loc != nil {
		stop = true
		s = removeSpan(s, loc)
	}
	if loc := reCont.FindStringIndex(s); loc != nil {
		s = removeSpan(s, loc)
	}
	if loc := reFree.FindStringIndex(s); loc != nil {
		then.Freeze = true
		s = removeSpan(s, loc)
	}
	if m := reReas.FindStringSubmatchIndex(s); m != nil {
		then.Reason = reasonMap[s[m[2]:m[3]]]
		s = removeSpan(s, m)
	}
	if m := reDec.FindStringSubmatchIndex(s); m != nil {
		then.Decision = strings.ToUpper(s[m[2]:m[3]])
		s = removeSpan(s, m)
	}
	s = reOnce.ReplaceAllString(s, " ")
	s = strings.ReplaceAll(s, ". ", " ")
	s = strings.Join(strings.Fields(s), " ")
	s = strings.Trim(s, " ,;:.")
	s = trimCondTail(s)

	cond := p.condition(s)
	warn := strings.Join(p.warn, "; ")

	if then.Decision == "" {
		return never(), then, stop, joinWarn(warn, "no decision phrase")
	}
	if then.Decision != "DECLINE" {
		then.Freeze = false
	}
	if c := verifyNumbers(text, cond); c != "" {
		warn = joinWarn(warn, c)
	}
	return cond, then, stop, warn
}

// trimCondTail drops the crumbs left after the decision phrase is removed
// ("…, then approve it and keep checking the rest" leaves "…, then"). A
// dangling conjunction or pronoun is never part of a condition, and keeping it
// would add a false leaf to an all-group and silently disable the whole rule.
func trimCondTail(s string) string {
	for {
		before := s
		s = strings.TrimRight(s, " \t,;.")
		for _, w := range []string{"then", "it", "this", "and", "or", "also", "plus"} {
			if s == w {
				s = ""
				break
			}
			if strings.HasSuffix(s, " "+w) {
				s = strings.TrimSpace(s[:len(s)-len(w)])
			}
		}
		if s == before {
			return s
		}
	}
}

func joinWarn(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	return a + "; " + b
}

func never() *Cond { return Leaf("?never", "eq", int64(0)) }

// verifyNumbers is the cheap half of the round-trip check: every number said in
// the text must survive into the compiled tree.
func verifyNumbers(text string, c *Cond) string {
	var nums []int64
	collectCondNums(c, &nums)
	for _, m := range reAnyNum.FindAllString(text, -1) {
		n := atoiSafe(m)
		found := false
		for _, x := range nums {
			if x == n {
				found = true
				break
			}
		}
		if !found {
			return "number " + m + " missing from compiled rule"
		}
	}
	return ""
}

var reAnyNum = regexp.MustCompile(`\b\d+\b`)
var reDigitRun = regexp.MustCompile(`\d+`)

func collectCondNums(c *Cond, out *[]int64) {
	if c == nil {
		return
	}
	if c.Kind == "leaf" {
		// Window sizes live in the feature name (f.out_count_10m), not in the value.
		for _, m := range reDigitRun.FindAllString(c.Fact, -1) {
			*out = append(*out, atoiSafe(m))
		}
	}
	if n, ok := c.Val.(int64); ok {
		*out = append(*out, n)
	}
	if arr, ok := c.Val.([]any); ok {
		for _, v := range arr {
			if n, ok := v.(int64); ok {
				*out = append(*out, n)
			}
		}
	}
	for _, k := range c.Kids {
		collectCondNums(k, out)
	}
}

// ---------- condition tree ----------

var fillers = []string{
	"on top of both of those ", "on top of both of them ", "on top of that ",
	"on top of those ", "on top of it ", "on top of all of that ",
	"both of those ", "both of them ", "both of these ", "all of those ",
	"all of them ", "either ", "also ", "plus ", "additionally ",
	"in addition ", "and ", "then ", "then", ", ", "; ", ". ",
	"it is the case that ", "it is true that ",
}

// prefixFillers is the subset that can be dropped before looking for a leading
// group word ("both … and …", "either … or …"). It deliberately keeps both/either.
var prefixFillers = []string{
	"on top of both of those ", "on top of both of them ", "on top of that ",
	"on top of those ", "on top of it ", "on top of all of that ",
	"also ", "plus ", "additionally ", "in addition ",
	"and ", "then ", "then", "or ", ", ", "; ", ". ",
	"it is the case that ", "it is true that ",
}

func stripPrefixFillers(s string) string {
	for {
		changed := false
		for _, f := range prefixFillers {
			if r, ok := cutPrefix(s, f); ok {
				s = r
				changed = true
			}
		}
		s = strings.TrimSpace(s)
		if !changed {
			return s
		}
	}
}

func stripFillers(s string) string {
	for {
		changed := false
		for _, f := range fillers {
			if r, ok := cutPrefix(s, f); ok {
				s = r
				changed = true
			}
		}
		s = strings.TrimSpace(s)
		if !changed {
			return s
		}
	}
}

func (p *pre) condition(s string) *Cond {
	s = strings.TrimSpace(s)
	for {
		if r, ok := cutAny(s, "if ", "when ", "whenever ", "provided that ", "in the case that ", "should "); ok {
			s = strings.TrimSpace(r)
			continue
		}
		break
	}
	s = stripPrefixFillers(s)
	if s == "" {
		return All()
	}
	if r, ok := cutAny(s, "it is not the case that ", "it is not true that ", "not "); ok {
		return Not(p.condition(r))
	}
	if r, ok := cutAny(s, "all of these:", "all of the following:", "all of them:", "every one of these:", "both of these are true:"); ok {
		return All(p.groupConds(r)...)
	}
	if r, ok := cutAny(s, "any one of these:", "any of these:", "any of the following:", "at least one of these:"); ok {
		return Any(p.groupConds(r)...)
	}
	if r, ok := cutBothBinary(s); ok {
		return All(p.condition(r[0]), p.condition(r[1]))
	}
	if r, ok := cutEitherBinary(s); ok {
		return Any(p.condition(r[0]), p.condition(r[1]))
	}
	if r, ok := cutThings(s); ok {
		return All(p.groupConds(r)...)
	}
	// §1.7: empty groups are said outright, with what they give.
	if strings.Contains(s, "empty list of conditions") || strings.Contains(s, "empty group of conditions") {
		if containsAny(s, "any one of", "any of", "at least one", "either", "none of", "no condition") {
			return Any()
		}
		if containsAny(s, "always true", "all of", "every", "both of") {
			return All()
		}
		return All()
	}

	items, kinds := splitClauses(s)
	items, kinds = mergeOrphans(items, kinds)
	// an "either ... or ..." group starts at the item that carries the word
	start := -1
	for i, it := range items {
		if strings.Contains(it, "either") {
			start = i
			break
		}
	}
	if start >= 0 {
		var kids []*Cond
		for _, it := range items[:start] {
			kids = append(kids, p.condition(it))
		}
		var alts []*Cond
		i := start
		for i < len(items) {
			it := stripFillers(strings.TrimSpace(items[i]))
			if r, ok := cutPrefix(it, "either "); ok {
				it = r
			} else if it == "either" {
				it = ""
			}
			it = strings.TrimSpace(it)
			if it == "" {
				i++
			} else if it == s {
				alts = append(alts, p.leaf(it))
				i++
			} else {
				alts = append(alts, p.condition(it))
				i++
			}
			// only "or" continues the alternatives; another "and" starts a new
			// sibling of the surrounding all.
			if i > 0 && i-1 < len(kinds) && kinds[i-1] != "or" {
				break
			}
		}
		for _, it := range items[i:] {
			kids = append(kids, p.condition(it))
		}
		if len(alts) == 0 {
			alts = append(alts, never())
		}
		kids = append(kids, Any(alts...))
		return All(kids...)
	}
	if len(items) == 1 {
		return p.leaf(items[0])
	}
	allOr := false
	for _, k := range kinds {
		if k == "and" || k == "list" {
			allOr = true
		}
	}
	if !allOr {
		return Any(p.leavesFrom(items)...)
	}
	return All(p.leavesFrom(items)...)
}

// groupConds reads a spoken list whose elements are separated by commas; each
// element may itself be a nested "both … and …" or "either … or …" group.
// A noun list ("transfers, MFS cash-outs, card payments or bill payments") has
// commas too, so fragments that do not read like a complete condition are
// rejoined before parsing.
func (p *pre) groupConds(s string) []*Cond {
	var items, kinds []string
	for _, seg := range splitOnCommas(s) {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			continue
		}
		items = append(items, seg)
		kinds = append(kinds, "list")
	}
	if len(items) == 0 {
		return []*Cond{never()}
	}
	items, _ = mergeOrphans(items, kinds)
	var out []*Cond
	for _, it := range items {
		seg := stripPrefixFillers(strings.TrimSpace(it))
		if seg == "" {
			continue
		}
		out = append(out, p.condition(seg))
	}
	if len(out) == 0 {
		return []*Cond{never()}
	}
	return out
}

func splitOnCommas(s string) []string {
	var out []string
	last := 0
	for i := 0; i < len(s); i++ {
		if s[i] == ',' || s[i] == ';' {
			out = append(out, s[last:i])
			last = i + 1
		}
	}
	out = append(out, s[last:])
	return out
}

// startsGroup reports whether a fragment is itself a grouping phrase, which may
// not contain a comparison of its own yet.
func startsGroup(s string) bool {
	s = stripPrefixFillers(strings.TrimSpace(s))
	return cutAnyBool(s, "both ", "either ", "all of these:", "all of the following:",
		"any one of these:", "any of these:", "any of the following:", "at least one of these:") ||
		reThings.MatchString(s)
}

func cutAnyBool(s string, words ...string) bool {
	for _, w := range words {
		if strings.HasPrefix(s, w) {
			return true
		}
	}
	return false
}

// splitAt picks the first separator in s for which the left side already reads
// like a complete condition. Separators inside a noun list ("transfers or MFS
// cash-outs") are skipped, because the left side there is still a noun phrase.
func splitAt(s, sep string) ([2]string, bool) {
	var out [2]string
	off := 0
	for {
		i := strings.Index(s[off:], sep)
		if i < 0 {
			return out, false
		}
		i += off
		left := strings.TrimSpace(s[:i])
		right := strings.TrimSpace(s[i+len(sep):])
		if left != "" && right != "" && hasComparison(left) &&
			(hasComparison(right) || startsGroup(right)) {
			out[0], out[1] = left, right
			return out, true
		}
		off = i + len(sep)
	}
}

// cutBothBinary splits "both A and B" once, leaving nested groups to the
// recursive calls. "both of these are true:" is handled as a list first.
func cutBothBinary(s string) ([2]string, bool) {
	var out [2]string
	if !strings.HasPrefix(s, "both ") {
		return out, false
	}
	return splitAt(s[len("both "):], " and ")
}

// cutEitherBinary splits "either A or B" once.
func cutEitherBinary(s string) ([2]string, bool) {
	var out [2]string
	if !strings.HasPrefix(s, "either ") || strings.HasPrefix(s, "either of ") {
		return out, false
	}
	return splitAt(s[len("either "):], " or ")
}

func (p *pre) leaves(s string) []*Cond {
	items, _ := splitClauses(s)
	return p.leavesFrom(items)
}

func (p *pre) leavesFrom(items []string) []*Cond {
	var out []*Cond
	for _, it := range items {
		it = strings.TrimSpace(it)
		if it == "" || stripFillers(it) == "" {
			continue
		}
		out = append(out, p.condition(it))
	}
	if len(out) == 0 {
		return []*Cond{never()}
	}
	return out
}

func cutBoth(s string) (string, bool) {
	if r, ok := cutPrefix(s, "both "); ok {
		return r, true
	}
	return s, false
}

var reThings = regexp.MustCompile(`\b(?:two|three|four|five|six|seven|eight|nine|ten|\d+)\s+(?:things?|conditions?)\b[^:]*:\s*`)

func cutThings(s string) (string, bool) {
	if loc := reThings.FindStringIndex(s); loc != nil {
		return s[loc[1]:], true
	}
	return s, false
}

// hasComparison reports whether a clause reads like a complete condition rather
// than the tail of a noun phrase. A noun phrase such as "transfers or MFS
// cash-outs" must not be split into two "conditions".
func hasComparison(s string) bool {
	if rePh.MatchString(s) {
		return true
	}
	return containsAny(s,
		" is ", " was ", " are ", " were ", " has ", " have ", " had ",
		" it's ", " never ", " contains ", " includes ", " equals ",
		" starts ", " ends ", " failed", " succeeded", " matched", " exists",
		" != ", " >= ", " <= ", " > ", " < ", " not ")
}

// mergeOrphans rejoins split fragments until each item looks like a full
// condition, so lists of event types ("transfers or logins") stay one fact.
func mergeOrphans(items, kinds []string) ([]string, []string) {
	sep := func(k string) string {
		switch k {
		case "and":
			return " and "
		case "list":
			return ", "
		default:
			return " or "
		}
	}
	var out, outK []string
	cur := ""
	curSep := ""
	for i, it := range items {
		if cur == "" {
			cur = it
		} else {
			cur += sep(curSep) + it
		}
		if i == len(items)-1 {
			out = append(out, cur)
			outK = append(outK, "")
			break
		}
		if hasComparison(cur) {
			out = append(out, cur)
			outK = append(outK, kinds[i])
			cur = ""
		}
		curSep = kinds[i]
	}
	if len(out) == 0 {
		return items, kinds
	}
	return out, outK
}

// splitClauses splits on top-level and / or / comma / semicolon.
func splitClauses(s string) ([]string, []string) {
	var items []string
	var kinds []string
	i := 0
	last := 0
	for i < len(s) {
		if strings.HasPrefix(s[i:], " and ") {
			items = append(items, s[last:i])
			kinds = append(kinds, "and")
			i += 5
			last = i
			continue
		}
		if strings.HasPrefix(s[i:], " or ") {
			items = append(items, s[last:i])
			kinds = append(kinds, "or")
			i += 4
			last = i
			continue
		}
		if s[i] == ',' || s[i] == ';' {
			items = append(items, s[last:i])
			kinds = append(kinds, "list")
			i++
			for i < len(s) && s[i] == ' ' {
				i++
			}
			last = i
			continue
		}
		i++
	}
	items = append(items, s[last:])
	// trim
	for i := range items {
		items[i] = strings.TrimSpace(items[i])
	}
	return items, kinds
}

// ---------- leaves ----------

type factHit struct {
	fact string
	op   string
	val  any
	used []int
}

func (p *pre) leaf(s string) *Cond {
	s = stripFillers(s)
	if s == "" {
		return never()
	}
	if r, ok := cutAny(s, "it is not the case that ", "it is not true that "); ok {
		return Not(p.leaf(r))
	}
	hit, ok := p.fact(s)
	if !ok {
		p.warnf("no fact recognised: %q", s)
		return never()
	}
	// A protected comparison in the clause (a boundary or a list) is the value
	// the rule compares with, even when the fact pattern already suggested one.
	if sp, ok := p.unusedPlaceholder(s, hit.used); ok {
		op, val := ageBandValue(hit.fact, sp.op, sp.val)
		return Leaf(hit.fact, op, val)
	}
	if hit.op != "" {
		// Facts like "the payee is new" carry an implicit true/false, but the
		// desk can still compare them with a different value on purpose
		// ("equals the number 1"), which must stay a type mismatch, not true.
		if op, val, ok := p.explicitCompare(s); ok {
			return Leaf(hit.fact, op, val)
		}
		return Leaf(hit.fact, hit.op, hit.val)
	}
	op, val, ok := p.opValue(s, hit.fact)
	if !ok {
		if isBoolFact(hit.fact) {
			if strings.Contains(s, "not ") {
				return Leaf(hit.fact, "eq", false)
			}
			return Leaf(hit.fact, "eq", true)
		}
		p.warnf("no comparison in %q", s)
		return never()
	}
	return Leaf(hit.fact, op, val)
}

func isBoolFact(f string) bool {
	switch f {
	case "counterparty.is_new", "counterparty.confirmed_fraud", "txn.geo_is_home", "event.success":
		return true
	}
	return false
}

func ageBandValue(fact, op string, val any) (string, any) {
	if fact == "event.customer.age_band" {
		if n, ok := val.(int64); ok && op == "gte" && n == 60 {
			return "eq", "60+"
		}
	}
	return op, val
}

// unusedPlaceholder returns the last protected comparison in the clause that the
// fact phrase itself did not consume (a boundary or a spoken list).
func (p *pre) unusedPlaceholder(s string, usedIdx []int) (special, bool) {
	used := map[int]bool{}
	for _, u := range usedIdx {
		used[u] = true
	}
	for i := len(p.spec) - 1; i >= 0; i-- {
		if !used[i] && strings.Contains(s, ph(i)) {
			return p.spec[i], true
		}
	}
	return special{}, false
}

var reCmp = regexp.MustCompile(`\b(?:is not equal to|is something other than|does not equal|is different from|is not the same as|is equal to|is exactly|equals?|is not|is|are|was|were|sent (?:by|over|via)|made (?:by|with))\b\s*`)

// explicitCompare finds a comparison the desk wrote out ("equals the number 1",
// "is false") instead of the implicit true/false of a boolean fact. The value
// keeps its own type, so the spec's deliberate type mismatches stay false.
func (p *pre) explicitCompare(s string) (string, any, bool) {
	off := 0
	for off < len(s) {
		loc := reCmp.FindStringIndex(s[off:])
		if loc == nil {
			return "", nil, false
		}
		start, end := off+loc[0], off+loc[1]
		word := strings.TrimSpace(s[start:end])
		if v, _, ok := p.literal(s[end:]); ok {
			op := "eq"
			switch word {
			case "is not equal to", "is something other than", "does not equal",
				"is different from", "is not the same as", "is not":
				op = "neq"
			}
			return op, v, true
		}
		off = end
	}
	return "", nil, false
}

var (
	reNeq   = regexp.MustCompile(`\b(?:is not equal to|is something other than|does not equal|is different from|is not the same as)\b\s*`)
	reIsMis = regexp.MustCompile(`\b(?:is|are|was|were)\s+(?:missing|absent|null)\b`)
	reEq    = regexp.MustCompile(`\b(?:is equal to|is exactly|equals?|is|are|was|were|sent (?:by|over|via)|made (?:by|with)|used)\b\s*`)
	reNotB  = regexp.MustCompile(`\bis not\b\s*`)
)

func (p *pre) opValue(s, fact string) (string, any, bool) {
	if reIsMis.MatchString(s) {
		return "is_missing", nil, true
	}
	if m := reNeq.FindStringIndex(s); m != nil {
		if v, _, ok := p.literal(s[m[1]:]); ok {
			return "neq", v, true
		}
		if isBoolFact(fact) {
			return "eq", false, true
		}
	}
	if m := reNotB.FindStringIndex(s); m != nil {
		if v, _, ok := p.literal(s[m[1]:]); ok {
			return "neq", v, true
		}
		if isBoolFact(fact) {
			return "eq", false, true
		}
	}
	if m := reEq.FindStringIndex(s); m != nil {
		if v, _, ok := p.literal(s[m[1]:]); ok {
			return "eq", v, true
		}
	}
	// a bare literal is still an equality (e.g. "elderly customers", "sent by RTGS")
	for i := 0; i < len(s); i++ {
		if v, _, ok := p.literal(s[i:]); ok && (i == 0 || !isWordByte(s[i-1])) {
			return "eq", v, true
		}
	}
	return "", nil, false
}
