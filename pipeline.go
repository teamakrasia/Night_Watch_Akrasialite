package main

import (
	"strings"

	"nightwatch/rules"
)

// pipeline.go implements Problem Statement §10.2 exactly, in order.

func ackBody() []byte {
	return jsonBytes(map[string]any{
		"decision":      "ACK",
		"reason_codes":  []string{"NONE"},
		"matched_rules": []string{},
		"actions":       []any{},
	})
}

func (s *Session) process(ev *Event) (int, []byte) {
	switch ev.Type {
	case "SESSION_START":
		// §1.8: the event takes its seq's turn even on compile failure; the night
		// still exists with config/accounts but no rules, so the ruleset's default
		// applies to later rule-engine events. A duplicate gets the same 422.
		s.history = append(s.history, ev)
		raw, _ := lookup(ev.M, "config.rules")
		if rr, ok := decodeRuleset(raw); ok {
			s.defDecision, s.defReason = rr.Default.Decision, rr.Default.Reason
		}
		rs, ok := compileRuleset(raw)
		if !ok {
			s.rs = nil
			return 422, errBody("COMPILATION_FAILED")
		}
		s.rs = rs
		return 200, ackBody()

	case "RULES_UPDATE":
		s.history = append(s.history, ev)
		raw, _ := lookup(ev.M, "rules")
		if rs, ok := compileRuleset(raw); ok {
			s.rs = rs
			return 200, ackBody()
		}
		return 422, errBody("COMPILATION_FAILED")

	case "ANALYST_VERDICT":
		s.history = append(s.history, ev)
		s.applyVerdict(ev)
		return 200, ackBody()
	}

	if isMoneyIn(ev.Type) {
		s.history = append(s.history, ev)
		s.credit(ev)
		return 200, s.moneyInBody(ev)
	}

	if isMoneyOut(ev.Type) {
		body := s.moneyOut(ev)
		s.history = append(s.history, ev)
		return 200, body
	}

	s.history = append(s.history, ev)
	return 200, ackBody()
}

func (s *Session) credit(ev *Event) {
	acctID, _ := lookupStr(ev.M, "account_id")
	if acct, ok := s.accounts[acctID]; ok {
		acct.Balance += intOf(ev.M["amount"])
	}
}

func (s *Session) moneyInBody(ev *Event) []byte {
	acctID, _ := lookupStr(ev.M, "account_id")
	var bal int64
	if acct, ok := s.accounts[acctID]; ok {
		bal = acct.Available()
	}
	var expl string
	if ev.Type == "SALARY_CREDIT" {
		expl = "Salary credited; money coming in is always approved and credited."
	} else {
		expl = "Incoming remittance credited; money coming in is always approved and credited."
	}
	return jsonBytes(map[string]any{
		"decision":      "APPROVE",
		"reason_codes":  []string{"NONE"},
		"matched_rules": []string{},
		"actions":       []any{},
		"balance_after": bal,
		"explanation":   expl,
	})
}

// systemBody builds a step-2/step-3 response (no rules, no facts).
func systemBody(decision, code string, bal int64, expl string) []byte {
	return jsonBytes(map[string]any{
		"decision":      decision,
		"reason_codes":  []string{code},
		"matched_rules": []string{},
		"actions":       []any{},
		"balance_after": bal,
		"explanation":   expl,
	})
}

func (s *Session) moneyOut(ev *Event) []byte {
	acctID, _ := lookupStr(ev.M, "account_id")
	acct := s.accounts[acctID]
	if acct == nil {
		// handler validated membership; be defensive anyway
		return systemBody("DECLINE", "INSUFFICIENT_FUNDS", 0, "Unknown account.")
	}
	amount := intOf(ev.M["amount"])

	// step 2: frozen
	if s.frozen[acctID] {
		return systemBody("DECLINE", "ACCOUNT_FROZEN", acct.Available(),
			"Account "+acctID+" is frozen; the payment is declined.")
	}
	// step 3: funds
	if acct.Available() < amount {
		return systemBody("DECLINE", "INSUFFICIENT_FUNDS", acct.Available(),
			"Available balance is lower than the amount; the payment is declined.")
	}

	// step 4: rule engine
	ctx := &evalCtx{s: s, ev: ev, cache: map[string]factResult{}}
	var out rules.Outcome
	if s.rs != nil {
		out = s.rs.Evaluate(ctx.fact)
	} else {
		out = rules.Outcome{
			Decision: s.defDecision,
			Reasons:  []string{s.defReason},
			Matched:  []string{},
		}
	}
	decision := out.Decision
	reasons := out.Reasons
	if len(reasons) == 0 {
		reasons = []string{"NONE"}
	}
	if len(out.Matched) == 0 {
		out.Matched = []string{}
	}

	// step 5: hold capacity
	hour := dhakaHourBucket(ev.TS)
	if decision == "HOLD" && s.holdsPerHour[hour] >= s.cfg.HoldCapacity {
		decision = "APPROVE"
		reasons = []string{"HOLD_CAPACITY_EXCEEDED"}
	}

	// step 6: freeze
	actions := []any{}
	if decision == "DECLINE" && out.Freeze {
		actions = []any{map[string]string{"type": "FREEZE", "account_id": acctID}}
		s.frozen[acctID] = true
	}

	// step 7: apply and store
	internalTo := ""
	if ev.Type == "TRANSFER" {
		if rail, _ := lookupStr(ev.M, "rail"); rail == "INTERNAL" {
			if to, ok := lookupStr(ev.M, "counterparty.account_id"); ok {
				if _, exists := s.accounts[to]; exists {
					internalTo = to
				}
			}
		}
	}
	// Facts describe state "just before this event" (account.balance in
	// particular), so snapshot them before step 7 changes the ledger.
	facts := s.factsFor(ctx)

	switch decision {
	case "APPROVE":
		acct.Balance -= amount
		if internalTo != "" && internalTo != acctID {
			s.accounts[internalTo].Balance += amount
		}
	case "HOLD":
		acct.Reserved += amount
		s.holds[ev.Seq] = &Hold{
			Amount: amount, Account: acctID, InternalTo: internalTo,
			Kind: ev.Type, Open: true,
		}
		s.holdsPerHour[hour]++
	}

	bal := acct.Available()

	return jsonBytes(map[string]any{
		"decision":      decision,
		"reason_codes":  reasons,
		"matched_rules": out.Matched,
		"actions":       actions,
		"balance_after": bal,
		"facts":         facts,
		"explanation":   explain(decision, out.Matched, reasons),
	})
}

func explain(decision string, matched, reasons []string) string {
	if len(matched) == 0 {
		return decision + " by default; reason " + strings.Join(reasons, ", ") + "."
	}
	return decision + " by " + strings.Join(matched, ", ") + " (" +
		strings.Join(reasons, ", ") + ")."
}

// factsFor returns exactly the keyword-table facts that an enabled live rule
// reads, computed for this event, with null for a missing value.
func (s *Session) factsFor(ctx *evalCtx) map[string]any {
	out := map[string]any{}
	if s.rs == nil {
		return out
	}
	names := map[string]bool{}
	for _, r := range s.rs.Rules {
		rules.CollectFacts(r.When, names)
	}
	for name := range names {
		if strings.HasPrefix(name, "event.") {
			continue
		}
		if !rules.KnownFact(name) {
			continue
		}
		v, ok := ctx.fact(name)
		if ok {
			out[name] = v
		} else {
			out[name] = nil
		}
	}
	return out
}

// applyVerdict implements §10.4.
func (s *Session) applyVerdict(ev *Event) {
	ref, _ := lookupInt(ev.M, "ref_seq")
	verdict, _ := lookupStr(ev.M, "verdict")

	var refEv *Event
	for _, h := range s.history {
		if h.Seq == ref {
			refEv = h
			break
		}
	}
	if refEv != nil && refEv.Type == "TRANSFER" && verdict == "FRAUD" {
		if payee, ok := lookupStr(refEv.M, "counterparty.account_id"); ok {
			s.fraudPayees[payee] = true
		}
	}

	h, ok := s.holds[ref]
	if !ok || !h.Open {
		return
	}
	switch verdict {
	case "FRAUD":
		if acct := s.accounts[h.Account]; acct != nil {
			acct.Reserved -= h.Amount
		}
		h.Open = false
	case "LEGIT":
		if acct := s.accounts[h.Account]; acct != nil {
			acct.Reserved -= h.Amount
			acct.Balance -= h.Amount
		}
		if h.InternalTo != "" {
			if to := s.accounts[h.InternalTo]; to != nil {
				to.Balance += h.Amount
			}
		}
		h.Open = false
	}
}
