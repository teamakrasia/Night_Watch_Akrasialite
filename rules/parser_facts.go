package rules

import (
	"regexp"
	"strings"
)

// ---------- fact recovery ----------

func (p *pre) isSince(s string) bool {
	if strings.Contains(s, " since ") || strings.Contains(s, "have passed") ||
		strings.Contains(s, "passed since") || strings.Contains(s, "how long") ||
		strings.Contains(s, "minutes ago") || strings.Contains(s, "mins ago") ||
		strings.Contains(s, "time since") {
		return true
	}
	for i := range p.spec {
		if strings.Contains(p.spec[i].raw, "ago") && strings.Contains(s, ph(i)) {
			return true
		}
	}
	return false
}

func hasCountWord(s string) bool {
	return containsAny(s, "number of", "count of", "how many", "times", "amount of")
}

func mentionsElapsed(s string) bool {
	return containsAny(s, "minute", "minutes", "mins", "hour", "hours", "how long", "elapsed", "time since")
}

var (
	reWinMin  = regexp.MustCompile(`(\d+)\s*(?:minutes?|mins?)\b`)
	reWinHour = regexp.MustCompile(`(\d+)\s*hours?\b`)
	reInc     = regexp.MustCompile(`\b(?:including|includes|counting) (?:this|the current) (?:one|event|payment|transfer|login|cash-out|transaction|purchase)\b|\b(?:this|the current) (?:one|event|payment|transfer|login|cash-out|transaction|purchase) (?:also )?counts\b|\b(?:this|the current) (?:one|event|payment|transfer|login) (?:is|gets) included\b`)
)

func lastWindow(s string) int {
	w := 0
	for _, m := range reWinMin.FindAllStringSubmatch(s, -1) {
		w = int(atoiSafe(m[1]))
	}
	for _, m := range reWinHour.FindAllStringSubmatch(s, -1) {
		w = int(atoiSafe(m[1])) * 60
	}
	return w
}

func keyOf(s string) string {
	switch {
	case containsAny(s, "same payee", "this payee", "that payee", "the payee", "payee's", "payee’s",
		"counterparty", "same beneficiary", "this beneficiary"):
		return KeyPayee
	case containsAny(s, "same card", "this card", "that card", "the card", "card used", "card's", "card’s"):
		return KeyCard
	case containsAny(s, "same device", "this device", "that device", "the device", "device used", "device's", "device’s"):
		return KeyDevice
	case containsAny(s, "same account", "this account", "that account", "the account", "account used", "account's", "account’s"):
		return KeyAccount
	case containsAny(s, "same customer", "this customer", "that customer", "the customer",
		"customer's", "customer’s", "same user", "this user", "user's", "same person"):
		return KeyCustomer
	}
	return ""
}

func typesOf(s string) map[string]bool {
	ts := map[string]bool{}
	if strings.Contains(s, "outgoing payment") || strings.Contains(s, "money out") {
		for k := range outs {
			ts[k] = true
		}
		return ts
	}
	if strings.Contains(s, "transfer") {
		ts[TTransfer] = true
	}
	if containsAny(s, "sent to", "paid this payee", "paid them", "paid the payee",
		"payees the customer", "payments to") {
		ts[TTransfer] = true
	}
	if strings.Contains(s, "mfs") || strings.Contains(s, "cash-out") ||
		strings.Contains(s, "cash out") || strings.Contains(s, "cashout") ||
		strings.Contains(s, "cash withdrawal") || strings.Contains(s, "withdrawal") ||
		strings.Contains(s, "mobile money") || strings.Contains(s, "mobile financial") ||
		strings.Contains(s, "agent") {
		ts[TMFS] = true
	}
	if containsAny(s, "card payment", "card transaction", "card txn", "card purchase",
		"card spend", "card charge", "payment with the card", "times this card",
		"card was used", "used this card", "used the card") {
		ts[TCard] = true
	}
	if containsAny(s, "bill payment", "bill pay", "paid a bill") {
		ts[TBill] = true
	}
	if containsAny(s, "login", "log in", "logged in", "log-in", "sign in", "signed in", "sign-in") {
		ts[TLogin] = true
	}
	if containsAny(s, "password reset", "reset the password", "password change") {
		ts[TPasswordReset] = true
	}
	if containsAny(s, "device change", "changed device", "changed the device", "moved to a new device") {
		ts[TDeviceChange] = true
	}
	if containsAny(s, "sim swap", "swapped the sim", "sim was swapped", "sim card was replaced", "replaced the sim") {
		ts[TSIMSwap] = true
	}
	if containsAny(s, "beneficiary", "saved a new payee", "added a payee") {
		ts[TBeneficiaryAdd] = true
	}
	if containsAny(s, "remittance", "money from abroad") {
		ts["REMITTANCE_IN"] = true
	}
	return ts
}

func firstWordAfter(s, marker string) string {
	i := strings.Index(s, marker)
	if i < 0 {
		return ""
	}
	f := strings.Fields(s[i+len(marker):])
	if len(f) == 0 {
		return ""
	}
	return f[0]
}

func (p *pre) hasPlaceholder(s string) bool {
	for i := range p.spec {
		if strings.Contains(s, ph(i)) {
			return true
		}
	}
	return false
}

// desc turns a spoken feature phrase into the keyword table's dimensions.
func (p *pre) desc(s string) (Desc, []int, bool) {
	agg := ""
	countish := containsAny(s, "number of", "count of", "how many", "times", "amount of")
	if !countish && p.hasPlaceholder(s) && containsAny(s,
		"payment", "payments", "transfer", "transfers", "cash-out", "cash-outs",
		"cash out", "cash outs", "login", "logins", "transaction", "transactions",
		"bill", "bills") {
		countish = true
	}
	switch {
	case containsAny(s, "largest", "biggest", "highest", "maximum"):
		agg = "max"
	case containsAny(s, "sum of", "total amount", "total of", "amounts of", "aggregate"):
		agg = "sum"
	case strings.Contains(s, "different") && countish:
		agg = "distinct"
	case countish:
		agg = "count"
	}
	if agg == "" {
		return Desc{}, nil, false
	}

	filt := ""
	failed := containsAny(s, "failed", "failure", "unsuccessful", "not successful",
		"did not succeed", "does not succeed", "didn't succeed", "never succeeded",
		"did not work", "never worked")
	switch {
	case failed:
		filt = "failed"
	case containsAny(s, "successful", "succeeded", "that worked", "which worked"):
		filt = "success"
	case containsAny(s, "never paid", "new payee", "new payees", "never seen", "never sent",
		"not paid before", "has not paid", "first time", "first_seen is null", "first seen is null"):
		filt = "newpayee"
	}

	inc := containsAny(s, "including this one", "this one included", "includes this one",
		"also counts", "also count", "current event counts", "current event also",
		"this event counts", "this one also", "including this event", "this event included",
		"counting this one", "counting this event", "including the current event",
		"including the current one", "counting the current event", "the current event counts",
		"the current event also counts", "this payment also counts", "including this payment",
		"and this payment too", "this one is included", "including it", "plus this one",
		"and this one", "this one too", "this event too") || reInc.MatchString(s)

	ts := typesOf(s)
	key := keyOf(s)
	field := ""

	if agg == "distinct" {
		switch {
		case strings.Contains(s, "agent"):
			ts = map[string]bool{TMFS: true}
			key, field = KeyAccount, "agent_id"
		default:
			w := firstWordAfter(s, "different ")
			switch {
			case strings.HasPrefix(w, "device"):
				ts = map[string]bool{TLogin: true}
				key, field = KeyCustomer, "device_id"
			case strings.HasPrefix(w, "customer"), strings.HasPrefix(w, "people"),
				strings.HasPrefix(w, "user"), strings.HasPrefix(w, "person"):
				ts = map[string]bool{TLogin: true, TTransfer: true}
				key, field = KeyDevice, "customer.id"
			case strings.HasPrefix(w, "sender"), strings.HasPrefix(w, "payer"),
				strings.HasPrefix(w, "account"):
				if strings.Contains(s, "payee") {
					ts = map[string]bool{TTransfer: true}
					key, field = KeyPayee, "account_id"
				}
			}
		}
	}

	var used []int
	for i := range p.spec {
		if !strings.Contains(s, ph(i)) {
			continue
		}
		v, ok := p.spec[i].val.(int64)
		if !ok {
			continue
		}
		if p.spec[i].op == "gte" && v == 10000 {
			filt = "big"
			used = append(used, i)
		}
		if (p.spec[i].op == "lte" || p.spec[i].op == "lt") && v == 100 {
			filt = "small"
			used = append(used, i)
		}
	}

	d := Desc{
		Agg: agg, Types: ts, Key: key, Window: lastWindow(s),
		Inc: inc, Filter: filt, Field: field,
	}
	if f := MatchFeature(d); f != nil {
		return Desc{Name: f.Name}, used, true
	}

	// The "current event counts" half of a feature's definition is often not
	// spoken; if exactly one row fits when the flag is flipped, take it.
	d.Inc = !d.Inc
	if f := MatchFeature(d); f != nil {
		return Desc{Name: f.Name}, used, true
	}
	return Desc{}, nil, false
}

// ---------- phrase table for built-in facts and event fields ----------

type fent struct {
	re   *regexp.Regexp
	fact string
	op   string
	val  any
}

var factPats = []fent{
	// counterparty built-ins (most specific first)
	{regexp.MustCompile(`\bconfirmed (?:as )?(?:a )?fraudster\b|\bconfirmed (?:as )?(?:a )?fraud\b|\bpayee (?:has been |is |was )?confirmed\b|\bknown fraudster\b|\bconfirmed fraudulent\b`), "counterparty.confirmed_fraud", "", nil},
	{regexp.MustCompile(`\bpayee (?:is|was) not new\b|\bhas (?:paid|sent to|transferred to) (?:this payee|them|it|that payee) before\b|\bnot the first time\b|\balready (?:paid|sent to) (?:this payee|them)\b`), "counterparty.is_new", "eq", false},
	{regexp.MustCompile(`\bnever (?:paid|sent|transferred|used)\b|\bnew payee\b|\bpayee (?:is|was) new\b|\bnot paid (?:this payee |them |it )?before\b|\bhas not (?:paid|sent|transferred)\b|\bfirst time\b|\bno (?:previous|earlier) (?:transfer|payment)\b|\bnot seen before\b|\bfirst (?:paid|pay|seen)\b[^.;]*\bnull\b`), "counterparty.is_new", "eq", true},
	{regexp.MustCompile(`\b(?:how many days ago|days since|number of days since)\b.*\bfirst (?:paid|pay|seen)\b|\bfirst_seen_days\b`), "counterparty.first_seen_days", "", nil},
	{regexp.MustCompile(`\bfirst[ _]seen\b`), "event.counterparty.first_seen", "", nil},

	// account / txn built-ins
	{regexp.MustCompile(`\bwhat the customer could still spend\b|\bavailable balance\b|\bremaining balance\b|\bspendable\b|\b(?:account|current) balance\b|\bbalance of (?:the|this) account\b|\bthe balance\b|\bmoney left\b`), "account.balance", "", nil},
	{regexp.MustCompile(`\bhour of the day\b|\bthe hour\b|\bwhat hour\b|\bdhaka hour\b|\bhour (?:a clock|on a clock)\b|\bhour of this event\b`), "txn.hour", "", nil},
	{regexp.MustCompile(`\b(?:made|sent|paid|used|initiated) (?:from|at) (?:the |their )?(?:customer'?s |customer’s )?home\b|\b(?:geo|location) is (?:exactly )?(?:the |their )?(?:customer'?s |customer’s )?home\b|\bsame as (?:the |their )?(?:customer'?s |customer’s )?home\b|\bwhether (?:it|the event|the payment) (?:was )?(?:made )?(?:at|from) home\b`), "txn.geo_is_home", "eq", true},
	{regexp.MustCompile(`\bpercent(?:age)?\b.*\b(?:average|avg) monthly\b|\bpercent(?:age)?\b.*\bmonthly (?:average|outgoing)\b|\bamount as a percentage of\b|\bshare of\b.*\bmonthly\b|\bpct of monthly\b`), "txn.amount_pct_of_monthly_avg", "", nil},

	// customer profile
	{regexp.MustCompile(`\bhome (?:city|district|geo|location|town)\b|\bwhere the customer (?:usually )?lives\b|\bcustomer'?s home\b|\bcustomer’s home\b`), "event.customer.home_geo", "", nil},
	{regexp.MustCompile(`\baverage monthly outgoing\b|\bavg monthly\b|\bmonthly average\b|\baverage monthly out\b|\busual monthly (?:spend|outgoing)\b`), "event.customer.avg_monthly_out", "", nil},
	{regexp.MustCompile(`\bdays since (?:the )?account (?:was )?opened\b|\baccount (?:was |is )?(?:opened|created)\b|\bopened (?:the |their )?account\b|\baccount\b[^.;]*\bold\b|\bhow old the account\b|\baccount age\b|\bage of the account\b|\baccount_age_days\b`), "event.customer.account_age_days", "", nil},
	{regexp.MustCompile(`\bdays since (?:the customer was )?last active\b|\blast active\b|\blast_active_days\b`), "event.customer.last_active_days", "", nil},
	{regexp.MustCompile(`\bage band\b|\baged\b|\bage of\b|\bage group\b`), "event.customer.age_band", "", nil},
	{regexp.MustCompile(`\bsegment\b|\bcustomer type\b|\b(?:student|salaried|business|elderly|expat|general)\b`), "event.customer.segment", "", nil},
	{regexp.MustCompile(`\bcustomer id\b|\bcustomer'?s id\b|\bwhich customer\b`), "event.customer.id", "", nil},

	// transfer / card detail
	{regexp.MustCompile(`\bpayee(?:'s)? account\b|\bcounterparty account\b|\baccount of the payee\b|\bpayee’s account\b`), "event.counterparty.account_id", "", nil},
	{regexp.MustCompile(`\bpayee(?:'s)? bank\b|\bbank of the payee\b|\bpayee’s bank\b`), "event.counterparty.bank", "", nil},
	{regexp.MustCompile(`\bpayee(?:'s)? name\b|\bname of the payee\b|\bpayee’s name\b`), "event.counterparty.name", "", nil},
	{regexp.MustCompile(`\bmerchant(?:'s)? category\b|\bwhat the merchant sells\b|\bkind of merchant\b|\bmerchant’s category\b`), "event.merchant.category", "", nil},
	{regexp.MustCompile(`\bmerchant(?:'s)? country\b|\bcountry of the merchant\b|\bmerchant’s country\b`), "event.merchant.country", "", nil},
	{regexp.MustCompile(`\bbill(?:er)? category\b|\bkind of bill\b|\bwhat kind of bill\b`), "event.biller_category", "", nil},
	{regexp.MustCompile(`\bsource country\b|\bwhere the remittance came from\b|\bsending country\b|\bcountry it came from\b`), "event.source_country", "", nil},
	{regexp.MustCompile(`\bentry mode\b|\bhow the card was used\b|\bpoint of sale\b|\bpos\b|\bonline\b`), "event.entry_mode", "", nil},
	{regexp.MustCompile(`\brail\b|\bsent (?:by|over|via)\b|\btransfer (?:by|over)\b|\b(?:npsb|beftn|rtgs)\b|\binternal\b`), "event.rail", "", nil},
	{regexp.MustCompile(`\bcard id\b|\bwhich card\b|\bthe card\b|\bcard used\b`), "event.card_id", "", nil},
	{regexp.MustCompile(`\bagent id\b|\bwhich agent\b|\bmfs agent\b|\bthe agent\b`), "event.agent_id", "", nil},
	{regexp.MustCompile(`\bold device(?: id)?\b|\bprevious device\b|\bdevice before the change\b`), "event.old_device_id", "", nil},
	{regexp.MustCompile(`\bnew device(?: id)?\b|\bdevice after the change\b`), "event.new_device_id", "", nil},
	{regexp.MustCompile(`\bbeneficiary(?:'s)? account\b|\baccount of the beneficiary\b|\bbeneficiary’s account\b`), "event.beneficiary.account_id", "", nil},
	{regexp.MustCompile(`\bbeneficiary(?:'s)? bank\b|\bbank of the beneficiary\b|\bbeneficiary’s bank\b`), "event.beneficiary.bank", "", nil},
	{regexp.MustCompile(`\bbeneficiary(?:'s)? name\b|\bname of the beneficiary\b|\bbeneficiary’s name\b`), "event.beneficiary.name", "", nil},

	// generic event fields (least specific, last)
	{regexp.MustCompile(`\blogin (?:failed|was unsuccessful|did not succeed)\b|\blogin was not successful\b|\bsign[- ]?in failed\b|\bwhether the login (?:failed|was unsuccessful)\b`), "event.success", "eq", false},
	{regexp.MustCompile(`\blogin (?:succeeded|worked|was successful)\b|\bsuccessful login\b|\blogin was successful\b|\bwhether the login (?:succeeded|worked|was successful)\b|\bwhether the login\b`), "event.success", "eq", true},
	{regexp.MustCompile(`\bmethod\b|\bhow the password was reset\b`), "event.method", "", nil},
	{regexp.MustCompile(`\bmemo\b|\bcustomer'?s note\b|\bfree text\b|\bnote (?:the customer )?wrote\b`), "event.memo", "", nil},
	{regexp.MustCompile(`\bdevice\b`), "event.device_id", "", nil},
	{regexp.MustCompile(`\b(?:location|place|geo|city|district)\b|\bwhere (?:it|the (?:payment|event|transfer)) (?:was )?made\b`), "event.geo", "", nil},
	{regexp.MustCompile(`\bref(?:erence)? seq\b|\bseq of the earlier event\b`), "event.ref_seq", "", nil},
	{regexp.MustCompile(`\bverdict\b`), "event.verdict", "", nil},
	{regexp.MustCompile(`\bevent type\b|\btype of (?:the )?event\b|\bevent is (?:a|an)\b|\bkind of event\b`), "event.type", "", nil},
	{regexp.MustCompile(`\baccount id\b|\bwhich account\b|\baccount of the customer\b|\bthe customer'?s account\b`), "event.account_id", "", nil},
	{regexp.MustCompile(`\bamount\b|\bhow much\b`), "event.amount", "", nil},
}

func (p *pre) fact(s string) (factHit, bool) {
	// 1. "minutes since" family
	if p.isSince(s) && (!hasCountWord(s) || mentionsElapsed(s)) {
		var f string
		switch {
		case strings.Contains(s, "beneficiary"):
			f = "counterparty.mins_since_beneficiary_add"
		case strings.Contains(s, "sim") && (strings.Contains(s, "swap") || strings.Contains(s, "replace")):
			f = "f.mins_since_sim_swap"
		case strings.Contains(s, "device") && containsAny(s, "chang", "switch", "moved", "move"):
			f = "f.mins_since_device_change"
		case strings.Contains(s, "password") && containsAny(s, "reset", "chang"):
			f = "f.mins_since_reset"
		case strings.Contains(s, "failed") && containsAny(s, "log", "sign"):
			f = "f.mins_since_fail"
		case containsAny(s, "successful", "succeeded") && containsAny(s, "log", "sign"):
			f = "f.mins_since_login"
		case strings.Contains(s, "outgoing payment") || (strings.Contains(s, "transfer") && strings.Contains(s, "cash")):
			f = "f.mins_since_out"
		}
		if f != "" {
			return factHit{fact: f}, true
		}
	}

	// 2. "latest ..." family (memo / method / new device)
	if containsAny(s, "memo", "note", "free text") &&
		containsAny(s, "latest", "most recent", "last", "previous", "earlier") &&
		containsAny(s, "transfer", "cash", "outgoing", "payment", "mfs") {
		switch {
		case containsAny(s, "cash", "outgoing", "cash-out"):
			return factHit{fact: "f.last_out_memo"}, true
		default:
			return factHit{fact: "f.last_memo"}, true
		}
	}
	if strings.Contains(s, "method") && strings.Contains(s, "reset") &&
		containsAny(s, "latest", "most recent", "last", "previous", "earlier") {
		return factHit{fact: "f.last_reset_method"}, true
	}
	if strings.Contains(s, "device change") &&
		(containsAny(s, "latest", "most recent", "last", "previous", "earlier") ||
			strings.Contains(s, "new device")) {
		return factHit{fact: "f.new_device"}, true
	}

	// 3. feature descriptor
	if d, used, ok := p.desc(s); ok {
		return factHit{fact: d.Name, used: used}, true
	}

	// 4. built-in facts and event fields
	for _, f := range factPats {
		if f.re.MatchString(s) {
			return factHit{fact: f.fact, op: f.op, val: f.val}, true
		}
	}
	return factHit{}, false
}
