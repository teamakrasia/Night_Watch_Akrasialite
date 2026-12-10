package rules

import (
	"fmt"
	"reflect"
	"testing"
)

type pcase struct {
	phrase string
	fact   string
	op     string
	val    any
}

func leaves(c *Cond, out *[]*Cond) {
	if c == nil {
		return
	}
	if c.Kind == "leaf" {
		*out = append(*out, c)
	}
	for _, k := range c.Kids {
		leaves(k, out)
	}
}

func dump(c *Cond) string {
	if c == nil {
		return "nil"
	}
	switch c.Kind {
	case "leaf":
		return fmt.Sprintf("{%s %s %v}", c.Fact, c.Op, c.Val)
	case "not":
		return "{not " + dump(c.Kids[0]) + "}"
	default:
		s := "{" + c.Kind + " "
		for _, k := range c.Kids {
			s += dump(k) + " "
		}
		return s + "}"
	}
}

func compileOne(t *testing.T, phrase string) *Cond {
	t.Helper()
	text := "If " + phrase + ", then decline it as an account takeover, and keep checking the rest."
	c, then, _, warn := CompileText(text)
	if then.Decision != "DECLINE" || then.Reason != "ACCOUNT_TAKEOVER" {
		t.Fatalf("outcome not parsed for %q: %+v", phrase, then)
	}
	if warn != "" {
		t.Logf("warn for %q: %s", phrase, warn)
	}
	return c
}

func TestParserPhrases(t *testing.T) {
	cases := []pcase{
		// counts
		{"the number of outgoing payments (transfers, MFS cash-outs, card payments or bill payments) from the same account in the 10 minutes before this one is 1 or more", "f.out_count_10m", "gte", int64(1)},
		{"the number of bill payments from the same account in the last 20 minutes is 1 or more", "f.bills_20m", "gte", int64(1)},
		{"the number of card payments on the same card in the past 30 minutes is 1 or more", "f.card_30m", "gte", int64(1)},
		{"the number of card payments on the same card in the last 5 minutes is 1 or more", "f.card_cnt_5m", "gte", int64(1)},
		{"the number of card payments on the same card in the last 10 minutes is 1 or more", "f.card_count_10m", "gte", int64(1)},
		{"the number of card payments on the same card in the last 15 minutes is 1 or more", "f.card_txn_15m", "gte", int64(1)},
		{"the number of MFS cash-outs of the same customer in the last 60 minutes is 1 or more", "f.cash_count_60m", "gte", int64(1)},
		{"the number of MFS cash-outs of the same account in the last 10 minutes is 1 or more", "f.cashouts_10m", "gte", int64(1)},
		{"the number of logins of the same device that failed in the last 30 minutes is 1 or more", "f.dev_fail_30m", "gte", int64(1)},
		{"the number of failed logins of the same customer in the last 25 minutes is 1 or more", "f.failed_25m", "gte", int64(1)},
		{"the number of failed logins of the same customer in the last 20 minutes is 1 or more", "f.failed_logins_20m", "gte", int64(1)},
		{"the number of failed logins of the same customer in the last 30 minutes is 1 or more", "f.failed_logins_30m", "gte", int64(1)},
		{"the number of failed logins of the same customer in the last 45 minutes is 2 or more", "f.failed_logins_45m", "gte", int64(2)},
		{"the number of failed logins of the same customer in the last 60 minutes is 1 or more", "f.failed_logins_60m", "gte", int64(1)},
		{"the number of outgoing payments from the same account in the last 60 minutes is 1 or more", "f.out_cnt_60m", "gte", int64(1)},
		{"the number of outgoing payments from the same account in the last 15 minutes is 1 or more", "f.out_count_15m", "gte", int64(1)},
		{"the number of outgoing payments from the same account in the last 20 minutes is 1 or more", "f.out_count_20m", "gte", int64(1)},
		{"the number of outgoing payments from the same account in the last 25 minutes is 1 or more", "f.out_count_25m", "gte", int64(1)},
		{"the number of outgoing payments from the same account in the last 30 minutes is 1 or more", "f.out_count_30m", "gte", int64(1)},
		{"the number of card payments on the same card with an amount of at most 100 in the last 10 minutes is 1 or more", "f.small_card_10m", "gte", int64(1)},
		{"the number of transfers or MFS cash-outs on the same device with an amount of at least 10000 in the last 60 minutes is 1 or more", "f.dev_big_60m", "gte", int64(1)},

		// sums
		{"the total amount of outgoing payments from the same account in the last 15 minutes is 50000 or more", "f.out_sum_15m", "gte", int64(50000)},
		{"the total amount of outgoing payments from the same account in the last 30 minutes is 50000 or more", "f.out_sum_30m", "gte", int64(50000)},
		{"the total amount of outgoing payments from the same account in the last 60 minutes is 50000 or more", "f.out_sum_60m", "gte", int64(50000)},
		{"the total amount of outgoing payments from the same account in the last 90 minutes is 50000 or more", "f.out_sum_90m", "gte", int64(50000)},
		{"the total amount of transfers or logins of the same customer in the last 60 minutes is 50000 or more", "f.cust_amt_60m", "gte", int64(50000)},
		{"the total amount sent to payees the customer has never paid before from the same account in the last 90 minutes is 50000 or more", "f.out_new_sum_90m", "gte", int64(50000)},
		{"the total amount of outgoing payments of the same account in the last 30 minutes including this one is 50000 or more", "f.out_sum_30m_inc", "gte", int64(50000)},

		// max
		{"the largest card payment on the same card in the last 30 minutes is 5000 or more", "f.card_max_30m", "gte", int64(5000)},
		{"the largest card payment on the same card in the last 120 minutes is 5000 or more", "f.card_max_120m", "gte", int64(5000)},
		{"the largest MFS cash-out of the same account in the last 45 minutes is 5000 or more", "f.cash_max_45m", "gte", int64(5000)},
		{"the largest transfer of the same account in the last 60 minutes is 5000 or more", "f.tr_max_60m", "gte", int64(5000)},

		// distinct
		{"the number of different agents among MFS cash-outs of the same account in the last 90 minutes is 1 or more", "f.agents_90m", "gte", int64(1)},
		{"the number of different accounts that sent transfers to the same payee in the last 30 minutes is 1 or more", "f.cp_senders_30m", "gte", int64(1)},
		{"the number of different devices used by the same customer in the last 60 minutes is 1 or more", "f.devices_60m", "gte", int64(1)},
		{"the number of different customers who used the same device in the last 60 minutes is 1 or more", "f.dev_people_60m", "gte", int64(1)},
		{"the number of different accounts that paid the same payee in the last 15 minutes is 1 or more", "f.senders_15m", "gte", int64(1)},
		{"the number of different accounts that paid the same payee in the last 60 minutes is 1 or more", "f.payers_60m", "gte", int64(1)},
		{"the number of different accounts that paid the same payee in the last 60 minutes including this one is 1 or more", "f.senders_to_cp_60m", "gte", int64(1)},

		// latest / minsince
		{"the memo of the latest transfer from the same account is \"Cash\"", "f.last_memo", "eq", "Cash"},
		{"the memo of the latest outgoing payment from the same account is \"Cash\"", "f.last_out_memo", "eq", "Cash"},
		{"the method of the latest password reset of the same customer is \"SMS_OTP\"", "f.last_reset_method", "eq", "SMS_OTP"},
		{"the minutes since the customer's latest SIM swap is 60 or less", "f.mins_since_sim_swap", "lte", int64(60)},
		{"how long since the customer last failed to log in is 5 or less", "f.mins_since_fail", "lte", int64(5)},
		{"how long since the customer last logged in successfully is 5 or less", "f.mins_since_login", "lte", int64(5)},
		{"how long since the last device change of the same customer is 5 or less", "f.mins_since_device_change", "lte", int64(5)},
		{"how long since the password reset of the same customer is 5 or less", "f.mins_since_reset", "lte", int64(5)},
		{"how long since the latest outgoing payment from the same account is 5 or less", "f.mins_since_out", "lte", int64(5)},
		{"the new device id from the latest device change of the same customer is \"D-9\"", "f.new_device", "eq", "D-9"},

		// built-ins
		{"the available balance of the account is 10000 or less", "account.balance", "lte", int64(10000)},
		{"the hour of the day is 2", "txn.hour", "eq", int64(2)},
		{"the payment was made from the customer's home", "txn.geo_is_home", "eq", true},
		{"the amount as a percentage of the average monthly outgoing is 100 or more", "txn.amount_pct_of_monthly_avg", "gte", int64(100)},
		{"the payee is new", "counterparty.is_new", "eq", true},
		{"the payee is not new", "counterparty.is_new", "eq", false},
		{"how many days ago the customer first paid this payee is 30 or more", "counterparty.first_seen_days", "gte", int64(30)},
		{"the payee has been confirmed as a fraudster", "counterparty.confirmed_fraud", "eq", true},
		{"how long since this customer added this payee as a beneficiary is 10 or less", "counterparty.mins_since_beneficiary_add", "lte", int64(10)},

		// event fields
		{"the amount is 50000 or more", "event.amount", "gte", int64(50000)},
		{"the transfer was sent by RTGS", "event.rail", "eq", "RTGS"},
		{"the memo contains any of these, ignoring case: \"Salary\", \"bonus\"", "event.memo", "contains_any", []any{"Salary", "bonus"}},
		{"the customer's segment is ELDERLY", "event.customer.segment", "eq", "ELDERLY"},
		{"the customer is elderly", "event.customer.segment", "eq", "ELDERLY"},
		{"the customer is aged 60 or more", "event.customer.age_band", "eq", "60+"},
		{"the merchant's category is \"GROCERY\"", "event.merchant.category", "eq", "GROCERY"},
		{"the entry mode is POS", "event.entry_mode", "eq", "POS"},
		{"the login succeeded", "event.success", "eq", true},
		{"the login failed", "event.success", "eq", false},
		{"the card is \"C-1\"", "event.card_id", "eq", "C-1"},
		{"the device is \"D-1\"", "event.device_id", "eq", "D-1"},
		{"the payee's account is \"X-1\"", "event.counterparty.account_id", "eq", "X-1"},
		{"the biller category is one of these: \"ELECTRICITY\", \"GAS\"", "event.biller_category", "in", []any{"ELECTRICITY", "GAS"}},
		{"the payee's bank is \"EBL\"", "event.counterparty.bank", "eq", "EBL"},
	}

	for _, c := range cases {
		cond := compileOne(t, c.phrase)
		var ls []*Cond
		leaves(cond, &ls)
		var hit *Cond
		for _, l := range ls {
			if l.Fact == c.fact {
				hit = l
				break
			}
		}
		if hit == nil {
			t.Errorf("%q:\n  want fact %s\n  got  %s", c.phrase, c.fact, dump(cond))
			continue
		}
		if hit.Op != c.op || !reflect.DeepEqual(hit.Val, c.val) {
			t.Errorf("%q: got {%s %s %v}, want {%s %s %v}", c.phrase, hit.Fact, hit.Op, hit.Val, c.fact, c.op, c.val)
		}
	}
}

func TestParserAllFeatureWording(t *testing.T) {
	cases := []pcase{
		{"the number of different agents among the earlier MFS cash-outs of the same account in the last 90 minutes including this one is 1 or more", "f.agents_90m", "gte", int64(1)},
		{"the number of bill payments of the same account in the last 20 minutes is 1 or more", "f.bills_20m", "gte", int64(1)},
		{"the number of card payments on the same card in the last 30 minutes is 1 or more", "f.card_30m", "gte", int64(1)},
		{"the number of card payments on the same card in the last 5 minutes is 1 or more", "f.card_cnt_5m", "gte", int64(1)},
		{"the number of card payments on the same card in the last 10 minutes is 1 or more", "f.card_count_10m", "gte", int64(1)},
		{"the largest card payment on the same card in the last 120 minutes is 5000 or more", "f.card_max_120m", "gte", int64(5000)},
		{"the largest card payment on the same card in the last 30 minutes is 5000 or more", "f.card_max_30m", "gte", int64(5000)},
		{"the number of card payments on the same card in the last 15 minutes is 1 or more", "f.card_txn_15m", "gte", int64(1)},
		{"the number of MFS cash-outs of the same customer in the last 60 minutes is 1 or more", "f.cash_count_60m", "gte", int64(1)},
		{"the largest MFS cash-out of the same account in the last 45 minutes is 5000 or more", "f.cash_max_45m", "gte", int64(5000)},
		{"the number of MFS cash-outs of the same account in the last 10 minutes is 1 or more", "f.cashouts_10m", "gte", int64(1)},
		{"the number of different accounts that sent transfers to the same payee in the last 30 minutes including this one is 1 or more", "f.cp_senders_30m", "gte", int64(1)},
		{"the total amount of transfers or logins of the same customer in the last 60 minutes is 50000 or more", "f.cust_amt_60m", "gte", int64(50000)},
		{"the number of transfers or MFS cash-outs on the same device with an amount of at least 10000 in the last 60 minutes is 1 or more", "f.dev_big_60m", "gte", int64(1)},
		{"the number of failed logins of the same device in the last 30 minutes is 1 or more", "f.dev_fail_30m", "gte", int64(1)},
		{"the number of different customers who used the same device in the last 60 minutes is 1 or more", "f.dev_people_60m", "gte", int64(1)},
		{"the number of different devices used by the same customer in the last 60 minutes is 1 or more", "f.devices_60m", "gte", int64(1)},
		{"the number of failed logins of the same customer in the last 25 minutes is 1 or more", "f.failed_25m", "gte", int64(1)},
		{"the memo of the latest transfer from the same account is \"Cash\"", "f.last_memo", "eq", "Cash"},
		{"the memo of the latest outgoing payment from the same account is \"Cash\"", "f.last_out_memo", "eq", "Cash"},
		{"the method of the latest password reset of the same customer is \"SMS_OTP\"", "f.last_reset_method", "eq", "SMS_OTP"},
		{"the new device id of the latest device change of the same customer is \"D-9\"", "f.new_device", "eq", "D-9"},
		{"the number of outgoing payments from the same account in the last 60 minutes is 1 or more", "f.out_cnt_60m", "gte", int64(1)},
		{"the total amount sent to payees the customer has never paid before from the same account in the last 90 minutes is 50000 or more", "f.out_new_sum_90m", "gte", int64(50000)},
		{"the total amount of outgoing payments of the same account in the last 30 minutes including this one is 50000 or more", "f.out_sum_30m_inc", "gte", int64(50000)},
		{"the total amount of outgoing payments from the same account in the last 90 minutes is 50000 or more", "f.out_sum_90m", "gte", int64(50000)},
		{"the number of different accounts that paid the same payee in the last 60 minutes is 1 or more", "f.payers_60m", "gte", int64(1)},
		{"the number of different accounts that sent transfers to the same payee in the last 15 minutes including this one is 1 or more", "f.senders_15m", "gte", int64(1)},
		{"the number of different accounts that sent transfers to the same payee in the last 60 minutes including this one is 1 or more", "f.senders_to_cp_60m", "gte", int64(1)},
		{"the number of card payments on the same card with an amount of at most 100 in the last 10 minutes is 1 or more", "f.small_card_10m", "gte", int64(1)},
		{"the largest transfer of the same account in the last 60 minutes is 5000 or more", "f.tr_max_60m", "gte", int64(5000)},
	}
	for _, c := range cases {
		cond := compileOne(t, c.phrase)
		var ls []*Cond
		leaves(cond, &ls)
		var hit *Cond
		for _, l := range ls {
			if l.Fact == c.fact {
				hit = l
				break
			}
		}
		if hit == nil {
			t.Errorf("%q:\n  want fact %s\n  got  %s", c.phrase, c.fact, dump(cond))
			continue
		}
		if hit.Op != c.op || !reflect.DeepEqual(hit.Val, c.val) {
			t.Errorf("%q: got {%s %s %v}, want {%s %s %v}", c.phrase, hit.Fact, hit.Op, hit.Val, c.fact, c.op, c.val)
		}
	}
}

func TestParserOutcomeFirstAndEmptyGroups(t *testing.T) {
	// Outcome first, rule body in two sentences.
	c, then, stop, warn := CompileText("Hold it for the analysts as mule activity. If the amount is 1000 or more, keep checking the rest.")
	if then.Decision != "HOLD" || then.Reason != "MULE_ACTIVITY" || stop || warn != "" {
		t.Fatalf("outcome first: then=%+v stop=%v warn=%q", then, stop, warn)
	}
	var ls []*Cond
	leaves(c, &ls)
	if len(ls) != 1 || ls[0].Fact != "event.amount" || ls[0].Op != "gte" {
		t.Fatalf("outcome first tree: %s", dump(c))
	}

	// Empty groups: all is true, any is false, empty value lists are false/true.
	for _, phrase := range []string{
		"all of an empty list of conditions are met, which is always true",
	} {
		c, _, _, _ := CompileText("Approve it with no fraud reason when " + phrase + ", and keep checking the rest.")
		if !Eval(c, func(string) (any, bool) { return nil, false }) {
			t.Fatalf("%q should be true: %s", phrase, dump(c))
		}
	}
	for _, phrase := range []string{
		"any one of an empty list of conditions is met, which is never true",
	} {
		c, _, _, _ := CompileText("Approve it with no fraud reason when " + phrase + ", and keep checking the rest.")
		if Eval(c, func(string) (any, bool) { return nil, false }) {
			t.Fatalf("%q should be false: %s", phrase, dump(c))
		}
	}
}

func TestParserWordingVariants(t *testing.T) {
	cases := []pcase{
		{"the number of unsuccessful logins of the same customer in the last 30 minutes is 1 or more", "f.failed_logins_30m", "gte", int64(1)},
		{"the number of logins that did not succeed for the same customer in the last 45 minutes is 1 or more", "f.failed_logins_45m", "gte", int64(1)},
		{"the number of logins that were unsuccessful of the same customer in the last 60 minutes is 2 or more", "f.failed_logins_60m", "gte", int64(2)},
		{"the customer's account was opened at least 1000 days ago", "event.customer.account_age_days", "gte", int64(1000)},
		{"the account is at least 1000 days old", "event.customer.account_age_days", "gte", int64(1000)},
		{"the number of times this card was used in the last 10 minutes is 3 or more", "f.card_count_10m", "gte", int64(3)},
		{"the number of MFS withdrawals of the same account in the last 10 minutes is 1 or more", "f.cashouts_10m", "gte", int64(1)},
		{"the memo of the latest transfer from the same account is \"Cash\"", "f.last_memo", "eq", "Cash"},
		{"the note on the most recent transfer from the same account is \"Rent\"", "f.last_memo", "eq", "Rent"},
		{"the note on the most recent MFS cash-out of the same account is \"Cash\"", "f.last_out_memo", "eq", "Cash"},
		{"the total amount of outgoing payments of the same account in the last 30 minutes, counting this one, is 50000 or more", "f.out_sum_30m_inc", "gte", int64(50000)},
		{"the total amount of outgoing payments of the same account in the last 30 minutes, the current event also counts, is 50000 or more", "f.out_sum_30m_inc", "gte", int64(50000)},
		{"the rail is none of these: \"NPSB\"", "event.rail", "not_in", []any{"NPSB"}},
		{"the amount is missing or null", "event.amount", "is_missing", nil},
	}
	for _, c := range cases {
		cond := compileOne(t, c.phrase)
		var ls []*Cond
		leaves(cond, &ls)
		if len(ls) != 1 {
			t.Errorf("%q: want one leaf, got %s", c.phrase, dump(cond))
			continue
		}
		got := ls[0]
		if got.Fact != c.fact || got.Op != c.op || !reflect.DeepEqual(got.Val, c.val) {
			t.Errorf("%q:\n  got  {%s %s %v}\n  want {%s %s %v}", c.phrase, got.Fact, got.Op, got.Val, c.fact, c.op, c.val)
		}
	}
}

func TestParserBooleanComparisons(t *testing.T) {
	// The desk sometimes compares a boolean fact with a deliberately wrong
	// type; §1.4 makes every operator except is_missing false then.
	cases := []struct {
		phrase string
		fact   string
		op     string
		val    any
	}{
		{"whether the payee is new equals the number 1", "counterparty.is_new", "eq", int64(1)},
		{"whether the payee is new equals true", "counterparty.is_new", "eq", true},
		{"whether the payee is new is false", "counterparty.is_new", "eq", false},
		{"whether the login succeeded equals the number 1", "event.success", "eq", int64(1)},
		{"whether the login succeeded is false", "event.success", "eq", false},
		{"whether the login worked is true", "event.success", "eq", true},
	}
	for _, c := range cases {
		cond := compileOne(t, c.phrase)
		var ls []*Cond
		leaves(cond, &ls)
		if len(ls) != 1 {
			t.Errorf("%q: want one leaf, got %s", c.phrase, dump(cond))
			continue
		}
		got := ls[0]
		if got.Fact != c.fact || got.Op != c.op || !reflect.DeepEqual(got.Val, c.val) {
			t.Errorf("%q:\n  got  {%s %s %v}\n  want {%s %s %v}", c.phrase, got.Fact, got.Op, got.Val, c.fact, c.op, c.val)
		}
	}

	// ... and the mismatch really evaluates false even when the fact is true.
	cond := compileOne(t, "whether the payee is new equals the number 1")
	if Eval(cond, func(string) (any, bool) { return true, true }) {
		t.Fatal("boolean type mismatch must be false")
	}
}

func TestParserNestedGrouping(t *testing.T) {
	cases := []struct{ phrase, want string }{
		{
			"any one of these: both the amount is 1 or more and the rail is RTGS, or the payee is new",
			"{any {all {event.amount gte 1} {event.rail eq RTGS} } {counterparty.is_new eq true} }",
		},
		{
			"both the amount is at least 1 and either the rail is RTGS or the payee is new",
			"{all {event.amount gte 1} {any {event.rail eq RTGS} {counterparty.is_new eq true} } }",
		},
		{
			"either both the amount is at least 1 and the rail is RTGS, or the payee is new",
			"{any {all {event.amount gte 1} {event.rail eq RTGS} } {counterparty.is_new eq true} }",
		},
		{
			"three things come together: the amount is at least 1, the rail is RTGS, and either the payee is new or the customer's segment is student",
			"{all {event.amount gte 1} {event.rail eq RTGS} {any {counterparty.is_new eq true} {event.customer.segment eq STUDENT} } }",
		},
		{
			"either the amount is at least 1 or the rail is RTGS or the payee is new",
			"{any {event.amount gte 1} {event.rail eq RTGS} {counterparty.is_new eq true} }",
		},
		{
			"all of these: the amount is 1 or more, and the rail is RTGS",
			"{all {event.amount gte 1} {event.rail eq RTGS} }",
		},
	}
	for _, c := range cases {
		got := dump(compileOne(t, c.phrase))
		if got != c.want {
			t.Errorf("%q:\n  got  %s\n  want %s", c.phrase, got, c.want)
		}
	}
}

func TestParserEmptyLists(t *testing.T) {
	// §1.7: "one of an empty list of values, which is never true" and
	// "all of an empty list of conditions are met, which is always true".
	c, _, _, _ := CompileText("Approve it with no fraud reason when the rail is one of an empty list of values, which is never true, and keep checking the rest.")
	var ls []*Cond
	leaves(c, &ls)
	if len(ls) != 1 || ls[0].Fact != "event.rail" || ls[0].Op != "in" {
		t.Fatalf("empty in: %s", dump(c))
	}
	if Eval(c, func(string) (any, bool) { return "NPSB", true }) {
		t.Fatal("in an empty list must be false")
	}

	c, _, _, _ = CompileText("Approve it with no fraud reason when the rail is none of an empty list of values, which is always true, and keep checking the rest.")
	if !Eval(c, func(string) (any, bool) { return "NPSB", true }) {
		t.Fatalf("not_in an empty list must be true: %s", dump(c))
	}

	c, _, _, _ = CompileText("Approve it with no fraud reason when the memo contains any of these, ignoring case: an empty list of values, and keep checking the rest.")
	ls = nil
	leaves(c, &ls)
	if len(ls) != 1 || ls[0].Fact != "event.memo" || ls[0].Op != "contains_any" {
		t.Fatalf("empty contains_any: %s", dump(c))
	}
	if Eval(c, func(string) (any, bool) { return "cash", true }) {
		t.Fatal("empty contains_any must be false")
	}
}
