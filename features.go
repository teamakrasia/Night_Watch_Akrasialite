package main

import (
	"strconv"
	"strings"

	"nightwatch/rules"
)

// features.go computes every keyword-table feature and built-in fact for the
// current event, strictly from the session history (Rule Language §1.6).

func typeKey(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return "s:" + x
	case bool:
		if x {
			return "b:1"
		}
		return "b:0"
	case int64:
		return "i:" + strconv.FormatInt(x, 10)
	case float64:
		return "f:" + strconv.FormatFloat(x, 'g', -1, 64)
	}
	return "o:" + strings.TrimSpace(string(jsonBytes(v)))
}

// keyValue reads the shared key dimension of an event.
func keyValue(m map[string]any, key string) (any, bool) {
	switch key {
	case rules.KeyAccount:
		return lookup(m, "account_id")
	case rules.KeyCustomer:
		return lookup(m, "customer.id")
	case rules.KeyCard:
		return lookup(m, "card_id")
	case rules.KeyDevice:
		return lookup(m, "device_id")
	case rules.KeyPayee:
		return lookup(m, "counterparty.account_id")
	}
	return nil, false
}

func windowOK(ts, cur int64, minutes int) bool {
	if minutes <= 0 {
		return true
	}
	return ts >= cur-int64(minutes)*60 && ts <= cur
}

func filterOK(m map[string]any, filter string) bool {
	switch filter {
	case "failed":
		b, ok := lookup(m, "success")
		return ok && b == false
	case "success":
		b, ok := lookup(m, "success")
		return ok && b == true
	case "big":
		a, ok := m["amount"].(int64)
		return ok && a >= 10000
	case "small":
		a, ok := m["amount"].(int64)
		return ok && a <= 100
	case "newpayee":
		cp, ok := m["counterparty"].(map[string]any)
		if !ok {
			return false
		}
		v, ok := cp["first_seen"]
		return !ok || v == nil
	}
	return true
}

func (c *evalCtx) feature(f *rules.FSpec) (any, bool) {
	curKey, ok := keyValue(c.ev.M, f.Key)
	if !ok {
		return nil, false
	}

	var (
		count    int64
		sum      int64
		maxv     int64
		hasMax   bool
		distinct       = map[string]bool{}
		latestTS int64 = -1
		latestV  any
		latestOK bool
	)

	consider := func(m map[string]any, ts int64) {
		typ, _ := m["type"].(string)
		if !f.Types[typ] {
			return
		}
		kv, ok := keyValue(m, f.Key)
		if !ok || typeKey(kv) != typeKey(curKey) {
			return
		}
		if !windowOK(ts, c.ev.TS, f.Window) {
			return
		}
		if !filterOK(m, f.Filter) {
			return
		}
		switch f.Agg {
		case "count":
			count++
		case "sum":
			if a, ok := m["amount"].(int64); ok {
				sum += a
			}
		case "max":
			if a, ok := m["amount"].(int64); ok && (!hasMax || a > maxv) {
				maxv, hasMax = a, true
			}
		case "distinct":
			if v, ok := lookup(m, f.Field); ok {
				distinct[typeKey(v)] = true
			}
		case "latest":
			if ts > latestTS {
				latestTS = ts
				latestV, latestOK = lookup(m, f.Field)
			}
		case "minsince":
			if ts > latestTS {
				latestTS = ts
			}
		}
	}

	for _, h := range c.s.history {
		consider(h.M, h.TS)
	}
	if f.Inc {
		consider(c.ev.M, c.ev.TS)
	}

	switch f.Agg {
	case "count":
		return count, true
	case "sum":
		return sum, true
	case "max":
		if hasMax {
			return maxv, true
		}
		return nil, false
	case "distinct":
		return int64(len(distinct)), true
	case "latest":
		if latestTS >= 0 && latestOK {
			return latestV, true
		}
		return nil, false
	case "minsince":
		if latestTS >= 0 {
			return (c.ev.TS - latestTS) / 60, true
		}
		return nil, false
	}
	return nil, false
}

// builtin resolves the eight built-in facts (Rule Language §1.5).
func (c *evalCtx) builtin(name string) (any, bool) {
	m := c.ev.M
	typ, _ := m["type"].(string)
	switch name {
	case "account.balance":
		if !isMoneyOut(typ) {
			return nil, false
		}
		acct, ok := c.s.accounts[strOf(m["account_id"])]
		if !ok {
			return nil, false
		}
		return acct.Available(), true

	case "txn.hour":
		if !isMoneyOut(typ) {
			return nil, false
		}
		return dhakaHour(c.ev.TS), true

	case "txn.geo_is_home":
		if !isMoneyOut(typ) {
			return nil, false
		}
		geo, ok := lookupStr(m, "geo")
		if !ok {
			return nil, false
		}
		home, ok := lookupStr(m, "customer.home_geo")
		if !ok {
			return nil, false
		}
		return geo == home, true

	case "txn.amount_pct_of_monthly_avg":
		if !isMoneyOut(typ) {
			return nil, false
		}
		amt, ok := m["amount"].(int64)
		if !ok {
			return nil, false
		}
		avg, _ := lookupInt(m, "customer.avg_monthly_out")
		if avg < 1 {
			avg = 1
		}
		return amt * 100 / avg, true

	case "counterparty.is_new":
		if typ != "TRANSFER" {
			return nil, false
		}
		cp, ok := m["counterparty"].(map[string]any)
		if !ok {
			return nil, false
		}
		fs, ok := cp["first_seen"]
		return !ok || fs == nil, true

	case "counterparty.first_seen_days":
		if typ != "TRANSFER" {
			return nil, false
		}
		cp, ok := m["counterparty"].(map[string]any)
		if !ok {
			return nil, false
		}
		fs, ok := cp["first_seen"].(string)
		if !ok {
			return nil, false
		}
		d, ok := parseDate(fs)
		if !ok {
			return nil, false
		}
		return dhakaDay(c.ev.TS) - d, true

	case "counterparty.confirmed_fraud":
		if typ != "TRANSFER" {
			return nil, false
		}
		payee, ok := lookupStr(m, "counterparty.account_id")
		if !ok {
			return nil, false
		}
		return c.s.fraudPayees[payee], true

	case "counterparty.mins_since_beneficiary_add":
		if typ != "TRANSFER" {
			return nil, false
		}
		payee, ok := lookupStr(m, "counterparty.account_id")
		if !ok {
			return nil, false
		}
		cust, ok := lookupStr(m, "customer.id")
		if !ok {
			return nil, false
		}
		found := false
		var latest int64
		for _, h := range c.s.history {
			if h.Type != "BENEFICIARY_ADD" {
				continue
			}
			hid, ok := lookupStr(h.M, "customer.id")
			if !ok || hid != cust {
				continue
			}
			bid, ok := lookupStr(h.M, "beneficiary.account_id")
			if !ok || bid != payee {
				continue
			}
			if !found || h.TS > latest {
				latest, found = h.TS, true
			}
		}
		if !found {
			return nil, false
		}
		return (c.ev.TS - latest) / 60, true
	}
	return nil, false
}

func strOf(v any) string {
	s, _ := v.(string)
	return s
}

// fact resolves one keyword for the current event, with a per-event cache.
func (c *evalCtx) fact(name string) (any, bool) {
	if r, ok := c.cache[name]; ok {
		return r.v, r.ok
	}
	r := factResult{}
	if strings.HasPrefix(name, "event.") {
		r.v, r.ok = lookup(c.ev.M, strings.TrimPrefix(name, "event."))
	} else if f := rules.Feature(name); f != nil {
		r.v, r.ok = c.feature(f)
	} else if rules.BuiltinFacts[name] {
		r.v, r.ok = c.builtin(name)
	}
	c.cache[name] = r
	return r.v, r.ok
}
