package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"
)

// ---------- helpers ----------

func testServer(t *testing.T) (*httptest.Server, *Store) {
	t.Helper()
	st := NewStore()
	mux := http.NewServeMux()
	mux.HandleFunc("/health", handleHealth)
	mux.HandleFunc("/decide", handleDecide(st))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, st
}

func postRaw(t *testing.T, url string, body []byte) (int, []byte) {
	t.Helper()
	resp, err := http.Post(url+"/decide", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	defer resp.Body.Close()
	rb, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return resp.StatusCode, rb
}

func postEv(t *testing.T, url string, ev map[string]any) (int, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(ev)
	status, rb := postRaw(t, url, b)
	var m map[string]any
	if err := json.Unmarshal(rb, &m); err != nil {
		t.Fatalf("body is not JSON: %q", rb)
	}
	return status, m
}

func TestOversizedRequestBodyRejected(t *testing.T) {
	srv, _ := testServer(t)
	body := append([]byte(`{"session_id":"V","seq":1,"type":"SESSION_END","ts":"2026-12-10T22:00:00+06:00","received_at":"2026-12-10T22:00:00+06:00"}`), bytes.Repeat([]byte{' '}, (8<<20)+1)...)
	status, response := postRaw(t, srv.URL, body)
	if status != http.StatusBadRequest || string(response) != `{"error":"MALFORMED_JSON"}` {
		t.Fatalf("oversized body response = %d %s", status, response)
	}
}

func TestReceivedAtCannotPrecedeEventTimestamp(t *testing.T) {
	srv, _ := testServer(t)
	ev := env("V", 1, "SESSION_END", t0)
	ev["received_at"] = "2026-12-10T21:59:59+06:00"
	status, body := postEv(t, srv.URL, ev)
	wantErr(t, status, body, http.StatusBadRequest, "INVALID_FIELD")
}

func TestTimestampRequiresDhakaOffset(t *testing.T) {
	srv, _ := testServer(t)
	ev := env("V", 1, "SESSION_END", t0)
	ev["ts"] = "2026-12-10T16:00:00Z"
	status, body := postEv(t, srv.URL, ev)
	wantErr(t, status, body, http.StatusBadRequest, "INVALID_FIELD")
}

func wantErr(t *testing.T, status int, body map[string]any, wantStatus int, wantCode string) {
	t.Helper()
	if status != wantStatus {
		t.Errorf("status = %d, want %d", status, wantStatus)
	}
	if got, _ := body["error"].(string); got != wantCode {
		t.Errorf("error = %v, want %s", body["error"], wantCode)
	}
	if len(body) != 1 {
		t.Errorf("error body has extra fields: %v", body)
	}
}

func cust(id string) map[string]any {
	return map[string]any{
		"id": id, "segment": "SALARIED", "age_band": "26-35",
		"account_age_days": 1000, "last_active_days": 1,
		"avg_monthly_out": 30000, "home_geo": "Dhaka",
	}
}

const t0 = "2026-12-10T22:00:00+06:00"

func tsMin(min int) string {
	base, _ := time.Parse("2006-01-02T15:04:05-07:00", t0)
	return base.Add(time.Duration(min) * time.Minute).Format("2006-01-02T15:04:05-07:00")
}

func mkRules(id string, prio int, enabled bool, text string) map[string]any {
	return map[string]any{"id": id, "priority": prio, "enabled": enabled, "text": text}
}

func mkRuleset(version string, rules ...map[string]any) map[string]any {
	arr := make([]any, 0, len(rules))
	for _, r := range rules {
		arr = append(arr, r)
	}
	return map[string]any{
		"version": version,
		"default": map[string]any{"decision": "APPROVE", "reason": "NONE"},
		"rules":   arr,
	}
}

func mkConfig(balance int64, gapMS int, holdCap int, rs map[string]any) map[string]any {
	return map[string]any{
		"night_start":            t0,
		"night_end":              tsMin(600),
		"hold_capacity_per_hour": holdCap,
		"gap_timeout_ms":         gapMS,
		"accounts": []any{
			map[string]any{"account_id": "A-1", "customer_id": "C-1", "balance": balance},
			map[string]any{"account_id": "A-2", "customer_id": "C-2", "balance": 5000},
		},
		"rules": rs,
	}
}

func env(session string, seq int, typ, ts string) map[string]any {
	return map[string]any{
		"session_id": session, "seq": seq, "type": typ,
		"ts": ts, "received_at": ts,
	}
}

func startEv(session string, cfg map[string]any) map[string]any {
	e := env(session, 1, "SESSION_START", t0)
	e["config"] = cfg
	return e
}

func loginEv(session string, seq int, ts string, ok bool) map[string]any {
	e := env(session, seq, "LOGIN", ts)
	e["customer"] = cust("C-1")
	e["device_id"] = "D-1"
	e["geo"] = "Dhaka"
	e["success"] = ok
	return e
}

func transferEv(session string, seq int, ts string, amount int64, payee, firstSeen any) map[string]any {
	e := env(session, seq, "TRANSFER", ts)
	e["customer"] = cust("C-1")
	e["account_id"] = "A-1"
	e["amount"] = amount
	e["rail"] = "NPSB"
	e["device_id"] = "D-1"
	e["geo"] = "Dhaka"
	e["counterparty"] = map[string]any{
		"account_id": payee, "bank": "Other Bank", "name": "Payee", "first_seen": firstSeen,
	}
	return e
}

func billEv(session string, seq int, ts string, amount int64) map[string]any {
	e := env(session, seq, "BILL_PAY", ts)
	e["customer"] = cust("C-1")
	e["account_id"] = "A-1"
	e["amount"] = amount
	e["biller_category"] = "ELECTRICITY"
	return e
}

// ---------- validation & error contract (Problem Statement Ãƒâ€šÃ‚Â§8.4) ----------

func TestValidationErrors(t *testing.T) {
	srv, _ := testServer(t)
	url := srv.URL

	cfg := mkConfig(10000, 150, 5, mkRuleset("V1"))
	if st, body := postEv(t, url, startEv("V", cfg)); st != 200 || body["decision"] != "ACK" {
		t.Fatalf("start: %d %v", st, body)
	}

	cases := []struct {
		name   string
		body   string
		status int
		code   string
	}{
		{"not json", `{`, 400, "MALFORMED_JSON"},
		{"not object", `[]`, 400, "MALFORMED_JSON"},
		{"trailing", `{"session_id":"V","seq":2,"type":"LOGIN","ts":"` + t0 + `","received_at":"` + t0 + `"}{}`, 400, "MALFORMED_JSON"},
		{"missing", `{"session_id":"V","seq":2,"type":"LOGIN"}`, 400, "MISSING_FIELD"},
		{"null field", `{"session_id":"V","seq":null,"type":"LOGIN","ts":"` + t0 + `","received_at":"` + t0 + `"}`, 400, "MISSING_FIELD"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st, body := postRaw(t, url, []byte(c.body))
			var m map[string]any
			json.Unmarshal(body, &m)
			wantErr(t, st, m, c.status, c.code)
		})
	}

	// field-level invalidity
	type badCase struct {
		ev     map[string]any
		status int
		code   string
	}
	bad := []badCase{
		{transferEv("V", 2, t0, 0, "X-1", nil), 400, "INVALID_FIELD"},
		{transferEv("V", 2, t0, -5, "X-1", nil), 400, "INVALID_FIELD"},
		{func() map[string]any { e := transferEv("V", 2, t0, 100, "X-1", nil); e["rail"] = "SWIFT"; return e }(), 400, "INVALID_FIELD"},
		{func() map[string]any {
			e := transferEv("V", 2, t0, 100, "X-1", nil)
			e["ts"] = "2026-12-10 22:00:00"
			return e
		}(), 400, "INVALID_FIELD"},
		{func() map[string]any {
			e := transferEv("V", 2, t0, 100, "X-1", nil)
			e["received_at"] = "yesterday"
			return e
		}(), 400, "INVALID_FIELD"},
		{func() map[string]any { e := transferEv("V", 2, t0, 100, "X-1", nil); e["memo"] = 7; return e }(), 400, "INVALID_FIELD"},
		{func() map[string]any { e := transferEv("V", 2, t0, 100, "X-1", nil); delete(e, "customer"); return e }(), 400, "MISSING_FIELD"},
		{func() map[string]any {
			e := transferEv("V", 2, t0, 100, "X-1", nil)
			delete(e["customer"].(map[string]any), "home_geo")
			return e
		}(), 400, "MISSING_FIELD"},
		{func() map[string]any {
			e := transferEv("V", 2, t0, 100, "X-1", nil)
			e["counterparty"].(map[string]any)["first_seen"] = "10 Dec 2026"
			return e
		}(), 400, "INVALID_FIELD"},
		{func() map[string]any {
			e := loginEv("V", 2, t0, true)
			e["success"] = "true"
			return e
		}(), 400, "INVALID_FIELD"},
		{func() map[string]any {
			e := loginEv("V", 2, t0, true)
			e["customer"].(map[string]any)["segment"] = "PLATINUM"
			return e
		}(), 400, "INVALID_FIELD"},
	}
	for _, c := range bad {
		st, body := postEv(t, url, c.ev)
		wantErr(t, st, body, c.status, c.code)
	}

	// unknown type / unknown session / unknown account
	{
		e := env("V", 2, "NOT_A_TYPE", t0)
		st, body := postEv(t, url, e)
		wantErr(t, st, body, 400, "UNKNOWN_TYPE")
	}
	{
		e := loginEv("NOPE", 1, t0, true)
		st, body := postEv(t, url, e)
		wantErr(t, st, body, 400, "UNKNOWN_SESSION")
	}
	{
		e := transferEv("V", 2, t0, 100, "X-1", nil)
		e["account_id"] = "A-404"
		st, body := postEv(t, url, e)
		wantErr(t, st, body, 400, "UNKNOWN_ACCOUNT")
	}
	{
		e := transferEv("V", 2, t0, 100, "A-999", nil)
		e["rail"] = "INTERNAL"
		st, body := postEv(t, url, e)
		wantErr(t, st, body, 400, "UNKNOWN_ACCOUNT")
	}

	// An invalid event must not consume its seq: the valid event with seq 2
	// goes through, and the night continues normally.
	if st, body := postEv(t, url, transferEv("V", 2, t0, 100, "X-1", nil)); st != 200 {
		t.Fatalf("valid seq 2 after invalid events: %d %v", st, body)
	}
	if st, body := postEv(t, url, loginEv("V", 3, tsMin(1), true)); st != 200 || body["decision"] != "ACK" {
		t.Fatalf("seq 3: %d %v", st, body)
	}
}

// ---------- idempotency, ordering, stale ----------

func TestDuplicateAndMismatch(t *testing.T) {
	srv, _ := testServer(t)
	url := srv.URL
	if st, body := postEv(t, url, startEv("D", mkConfig(10000, 150, 5, mkRuleset("V1")))); st != 200 {
		t.Fatalf("start: %d %v", st, body)
	}

	ev := transferEv("D", 2, t0, 100, "X-1", nil)
	b, _ := json.Marshal(ev)
	st1, body1 := postRaw(t, url, b)
	if st1 != 200 {
		t.Fatalf("first: %d %s", st1, body1)
	}

	// Same payload, different field order and a different received_at: it is
	// still the same delivery and must repeat the stored response byte for byte.
	ev2 := transferEv("D", 2, t0, 100, "X-1", nil)
	ev2["received_at"] = "2026-12-10T22:00:09+06:00"
	b2, _ := json.Marshal(ev2)
	st2, body2 := postRaw(t, url, b2)
	if st2 != 200 || !bytes.Equal(body1, body2) {
		t.Fatalf("duplicate changed the answer: %d\n%s\n%s", st2, body1, body2)
	}

	// Different payload on the same seq.
	ev3 := transferEv("D", 2, t0, 200, "X-1", nil)
	b3, _ := json.Marshal(ev3)
	st3, body3 := postRaw(t, url, b3)
	var m3 map[string]any
	json.Unmarshal(body3, &m3)
	wantErr(t, st3, m3, 409, "PAYLOAD_MISMATCH")

	// A gap is waited out then skipped; the late copy is stale.
	if st, body := postEv(t, url, loginEv("D", 3, tsMin(1), true)); st != 200 {
		t.Fatalf("seq 3: %d %v", st, body)
	}
	if st, body := postEv(t, url, billEv("D", 5, tsMin(3), 50)); st != 200 {
		t.Fatalf("seq 5 buffered: %d %v", st, body)
	}
	time.Sleep(400 * time.Millisecond) // gap_timeout_ms is 150

	// seq 6 proves the night has moved past 4.
	if st, body := postEv(t, url, loginEv("D", 6, tsMin(4), true)); st != 200 {
		t.Fatalf("seq 6: %d %v", st, body)
	}
	st4, body4 := postEv(t, url, loginEv("D", 4, tsMin(2), true))
	wantErr(t, st4, body4, 409, "STALE_SEQ")
}

func TestOutOfOrderWave(t *testing.T) {
	srv, _ := testServer(t)
	url := srv.URL
	if st, body := postEv(t, url, startEv("W", mkConfig(10000, 1500, 5, mkRuleset("V1")))); st != 200 {
		t.Fatalf("start: %d %v", st, body)
	}

	// seq 2 is delayed inside the wave; seq 3 and 4 arrive first.
	type res struct {
		seq    int
		status int
		body   map[string]any
	}
	ch := make(chan res, 3)
	go func() { st, b := postEv(t, url, loginEv("W", 3, tsMin(2), true)); ch <- res{3, st, b} }()
	go func() { st, b := postEv(t, url, billEv("W", 4, tsMin(3), 50)); ch <- res{4, st, b} }()
	time.Sleep(30 * time.Millisecond)
	go func() { st, b := postEv(t, url, loginEv("W", 2, tsMin(1), true)); ch <- res{2, st, b} }()

	seen := map[int]int{}
	for i := 0; i < 3; i++ {
		r := <-ch
		if r.status != 200 {
			t.Errorf("seq %d: %d %v", r.seq, r.status, r.body)
		}
		seen[r.seq] = r.status
	}
	if len(seen) != 3 {
		t.Fatalf("missing responses: %v", seen)
	}
}

// ---------- compilation: 422 takes its turn ----------

func TestCompilationFailedTakesSeq(t *testing.T) {
	srv, _ := testServer(t)
	url := srv.URL
	cfg := mkConfig(10000, 150, 5, mkRuleset("V1",
		mkRules("R-OK", 10, true, "If the amount is 100 or more, decline it as card testing, and keep checking the rest."),
	))
	if st, body := postEv(t, url, startEv("C", cfg)); st != 200 {
		t.Fatalf("start: %d %v", st, body)
	}

	bad := env("C", 2, "RULES_UPDATE", tsMin(1))
	bad["rules"] = mkRuleset("V2",
		mkRules("R-BAD", 10, true, "If the amount is 5 or more, ignore the event."),
	)
	b, _ := json.Marshal(bad)
	st, body := postRaw(t, url, b)
	var m map[string]any
	json.Unmarshal(body, &m)
	wantErr(t, st, m, 422, "COMPILATION_FAILED")

	// Duplicate of the 422 repeats it.
	st2, body2 := postRaw(t, url, b)
	if st2 != 422 || !bytes.Equal(body, body2) {
		t.Fatalf("duplicate 422: %d %s", st2, body2)
	}

	// The failed update consumed seq 2; seq 3 is next and the previous ruleset
	// is still in force.
	if st, body := postEv(t, url, transferEv("C", 3, tsMin(2), 500, "X-1", nil)); st != 200 {
		t.Fatalf("seq 3: %d %v", st, body)
	}

	// A valid update applies for later events.
	good := env("C", 4, "RULES_UPDATE", tsMin(3))
	good["rules"] = mkRuleset("V3",
		mkRules("R-HOLD", 10, true, "If the amount is 100 or more, hold it for the analysts as mule activity, and keep checking the rest."),
	)
	if st, body := postEv(t, url, good); st != 200 {
		t.Fatalf("update: %d %v", st, body)
	}
	st5, body5 := postEv(t, url, transferEv("C", 5, tsMin(4), 500, "X-1", nil))
	if st5 != 200 || body5["decision"] != "HOLD" {
		t.Fatalf("seq 5: %d %v", st5, body5)
	}
}

// ---------- verdicts, holds and freeze ----------

func TestHoldVerdictAndFreeze(t *testing.T) {
	srv, _ := testServer(t)
	url := srv.URL
	rs := mkRuleset("V1",
		mkRules("R-HOLD", 10, true, "If the amount is 1000 or more, hold it for the analysts as mule activity, and keep checking the rest."),
		mkRules("R-FREEZE", 20, true, "If the amount is 5000 or more, decline it as account takeover, freeze the account, and don't check any further rules."),
	)
	if st, body := postEv(t, url, startEv("H", mkConfig(10000, 150, 5, rs))); st != 200 {
		t.Fatalf("start: %d %v", st, body)
	}

	// HOLD reserves the amount; available drops at once.
	st2, b2 := postEv(t, url, transferEv("H", 2, tsMin(1), 2000, "X-1", nil))
	if st2 != 200 || b2["decision"] != "HOLD" || b2["balance_after"].(float64) != 8000 {
		t.Fatalf("hold: %d %v", st2, b2)
	}

	// FRAUD releases the reservation.
	verdict := env("H", 3, "ANALYST_VERDICT", tsMin(2))
	verdict["ref_seq"] = 2
	verdict["verdict"] = "FRAUD"
	if st, body := postEv(t, url, verdict); st != 200 || body["decision"] != "ACK" {
		t.Fatalf("verdict: %d %v", st, body)
	}

	// A 2000 transfer is approved again (available is 10000).
	st4, b4 := postEv(t, url, billEv("H", 4, tsMin(3), 100))
	if st4 != 200 || b4["balance_after"].(float64) != 9900 {
		t.Fatalf("after fraud release: %d %v", st4, b4)
	}

	// A DECLINE with freeze produces the action and freezes the account.
	st5, b5 := postEv(t, url, transferEv("H", 5, tsMin(4), 6000, "X-1", nil))
	if st5 != 200 || b5["decision"] != "DECLINE" {
		t.Fatalf("freeze decline: %d %v", st5, b5)
	}
	acts, _ := b5["actions"].([]any)
	if len(acts) != 1 {
		t.Fatalf("actions = %v", b5["actions"])
	}
	act := acts[0].(map[string]any)
	if act["type"] != "FREEZE" || act["account_id"] != "A-1" {
		t.Fatalf("action = %v", act)
	}

	st6, b6 := postEv(t, url, billEv("H", 6, tsMin(5), 10))
	if st6 != 200 || b6["decision"] != "DECLINE" || b6["reason_codes"].([]any)[0] != "ACCOUNT_FROZEN" {
		t.Fatalf("frozen account: %d %v", st6, b6)
	}
	if b6["balance_after"].(float64) != 9900 {
		t.Fatalf("balance after frozen decline = %v, want 9900", b6["balance_after"])
	}
}

func TestLegitCaptureInternal(t *testing.T) {
	srv, store := testServer(t)
	url := srv.URL
	rs := mkRuleset("V1",
		mkRules("R-HOLD", 10, true, "If the amount is 1000 or more, hold it for the analysts as mule activity, and keep checking the rest."),
	)
	if st, body := postEv(t, url, startEv("L", mkConfig(10000, 150, 5, rs))); st != 200 {
		t.Fatalf("start: %d %v", st, body)
	}
	ev := transferEv("L", 2, tsMin(1), 1000, "A-2", nil)
	ev["rail"] = "INTERNAL"
	st, b := postEv(t, url, ev)
	if st != 200 || b["decision"] != "HOLD" {
		t.Fatalf("hold: %d %v", st, b)
	}
	if b["balance_after"].(float64) != 9000 {
		t.Fatalf("hold available: %v", b["balance_after"])
	}
	verdict := env("L", 3, "ANALYST_VERDICT", tsMin(2))
	verdict["ref_seq"] = 2
	verdict["verdict"] = "LEGIT"
	if st, body := postEv(t, url, verdict); st != 200 {
		t.Fatalf("verdict: %d %v", st, body)
	}

	sess, ok := store.Get("L")
	if !ok {
		t.Fatal("session missing")
	}
	if got := sess.accounts["A-1"]; got.Balance != 9000 || got.Reserved != 0 {
		t.Fatalf("sender after capture: %+v", got)
	}
	if got := sess.accounts["A-2"]; got.Balance != 6000 {
		t.Fatalf("receiver after capture: %+v", got)
	}
}

func TestHoldCapacity(t *testing.T) {
	srv, _ := testServer(t)
	url := srv.URL
	rs := mkRuleset("V1",
		mkRules("R-HOLD", 10, true, "If the amount is 100 or more, hold it for the analysts as mule activity, and keep checking the rest."),
	)
	if st, body := postEv(t, url, startEv("K", mkConfig(100000, 150, 1, rs))); st != 200 {
		t.Fatalf("start: %d %v", st, body)
	}
	st2, b2 := postEv(t, url, transferEv("K", 2, tsMin(1), 500, "X-1", nil))
	if st2 != 200 || b2["decision"] != "HOLD" {
		t.Fatalf("first hold: %d %v", st2, b2)
	}
	st3, b3 := postEv(t, url, transferEv("K", 3, tsMin(2), 500, "X-2", nil))
	if st3 != 200 || b3["decision"] != "APPROVE" {
		t.Fatalf("capacity approve: %d %v", st3, b3)
	}
	if got := b3["reason_codes"].([]any); len(got) != 1 || got[0] != "HOLD_CAPACITY_EXCEEDED" {
		t.Fatalf("reason_codes = %v", b3["reason_codes"])
	}
	if got := b3["matched_rules"].([]any); len(got) != 1 || got[0] != "R-HOLD" {
		t.Fatalf("matched_rules changed: %v", b3["matched_rules"])
	}
	if b3["balance_after"].(float64) != 99000 {
		t.Fatalf("capacity-approved event should debit: %v", b3["balance_after"])
	}
}

// ---------- facts contract ----------

func TestFactsOnlyEnabledLiveRules(t *testing.T) {
	srv, _ := testServer(t)
	url := srv.URL
	rs := mkRuleset("V1",
		mkRules("R-1", 10, true, "If the number of outgoing payments from the same account in the last 10 minutes is 1 or more, decline it as card testing, and keep checking the rest."),
		mkRules("R-2", 20, true, "If the amount is 10 or more, approve it with no fraud reason, and keep checking the rest."),
		mkRules("R-OFF", 30, false, "If the number of MFS cash-outs of the same account in the last 10 minutes is 1 or more, hold it for the analysts as mule activity, and keep checking the rest."),
		mkRules("R-GHOST", 40, true, "If the risk score is 10 or more, hold it for the analysts as mule activity, and keep checking the rest."),
	)
	if st, body := postEv(t, url, startEv("F", mkConfig(10000, 150, 5, rs))); st != 200 {
		t.Fatalf("start: %d %v", st, body)
	}
	st, b := postEv(t, url, transferEv("F", 2, tsMin(1), 500, "X-1", nil))
	if st != 200 {
		t.Fatalf("money: %d %v", st, b)
	}
	facts, ok := b["facts"].(map[string]any)
	if !ok {
		t.Fatalf("facts missing: %v", b)
	}
	want := map[string]any{"f.out_count_10m": float64(0)}
	if !reflect.DeepEqual(facts, want) {
		t.Fatalf("facts = %v, want %v", facts, want)
	}
}

func TestFactsMissingIsNull(t *testing.T) {
	srv, _ := testServer(t)
	url := srv.URL
	rs := mkRuleset("V1",
		mkRules("R-1", 10, true, "If the minutes since the customer's latest SIM swap is 60 or less, decline it as account takeover, and keep checking the rest."),
	)
	if st, body := postEv(t, url, startEv("M", mkConfig(10000, 150, 5, rs))); st != 200 {
		t.Fatalf("start: %d %v", st, body)
	}
	st, b := postEv(t, url, transferEv("M", 2, tsMin(1), 500, "X-1", nil))
	if st != 200 {
		t.Fatalf("money: %d %v", st, b)
	}
	facts := b["facts"].(map[string]any)
	v, present := facts["f.mins_since_sim_swap"]
	if !present || v != nil {
		t.Fatalf("missing fact must be present and null, got %v", facts)
	}
}

func TestFeatureWindowInclusiveAndInc(t *testing.T) {
	srv, _ := testServer(t)
	url := srv.URL
	rs := mkRuleset("V1",
		mkRules("R-1", 10, true, "If the total amount of outgoing payments of the same account in the last 30 minutes is 1 or more, approve it with no fraud reason, and keep checking the rest."),
		mkRules("R-2", 20, true, "If the total amount of outgoing payments of the same account in the last 30 minutes including this one is 1 or more, approve it with no fraud reason, and keep checking the rest."),
		mkRules("R-3", 30, true, "If the number of failed logins of the same customer in the last 45 minutes is 1 or more, approve it with no fraud reason, and keep checking the rest."),
	)
	if st, body := postEv(t, url, startEv("G", mkConfig(100000, 150, 5, rs))); st != 200 {
		t.Fatalf("start: %d %v", st, body)
	}

	// First money-out at t0+0: no earlier event, inc counts itself.
	_, b2 := postEv(t, url, billEv("G", 2, t0, 300))
	f2 := b2["facts"].(map[string]any)
	if f2["f.out_sum_30m"] != float64(0) || f2["f.out_sum_30m_inc"] != float64(300) {
		t.Fatalf("first sums: %v", f2)
	}

	// Second at t0+1: earlier 300, inc counts 300+500.
	_, b3 := postEv(t, url, billEv("G", 3, tsMin(1), 500))
	f3 := b3["facts"].(map[string]any)
	if f3["f.out_sum_30m"] != float64(300) || f3["f.out_sum_30m_inc"] != float64(800) {
		t.Fatalf("second sums: %v", f3)
	}

	// A failed login exactly 45 minutes after the first counts (inclusive).
	if _, b := postEv(t, url, loginEv("G", 4, t0, false)); b["decision"] != "ACK" {
		t.Fatalf("login: %v", b)
	}
	_, b5 := postEv(t, url, billEv("G", 5, tsMin(45), 10))
	f5 := b5["facts"].(map[string]any)
	if f5["f.failed_logins_45m"] != float64(1) {
		t.Fatalf("45m inclusive: %v", f5)
	}
	// One second later the login is outside [t-45m, t].
	base, _ := time.Parse("2006-01-02T15:04:05-07:00", t0)
	later := base.Add(45*time.Minute + time.Second).Format("2006-01-02T15:04:05-07:00")
	_, b6 := postEv(t, url, billEv("G", 6, later, 10))
	f6 := b6["facts"].(map[string]any)
	if f6["f.failed_logins_45m"] != float64(0) {
		t.Fatalf("45m exclusive: %v", f6)
	}
}

// ---------- concurrency, ledger and isolation ----------

func TestConcurrentNoOverspend(t *testing.T) {
	srv, _ := testServer(t)
	url := srv.URL
	if st, body := postEv(t, url, startEv("X", mkConfig(1000, 1500, 5, mkRuleset("V1")))); st != 200 {
		t.Fatalf("start: %d %v", st, body)
	}

	const n = 30
	var wg sync.WaitGroup
	results := make([]map[string]any, n)
	statuses := make([]int, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ev := transferEv("X", 2+i, tsMin(1+i), 100, fmt.Sprintf("X-%d", i), nil)
			statuses[i], results[i] = postEv(t, url, ev)
		}(i)
	}
	wg.Wait()

	approvals := 0
	for i := 0; i < n; i++ {
		if statuses[i] != 200 {
			t.Fatalf("seq %d: status %d %v", 2+i, statuses[i], results[i])
		}
		switch results[i]["decision"] {
		case "APPROVE":
			approvals++
		case "DECLINE":
			if results[i]["reason_codes"].([]any)[0] != "INSUFFICIENT_FUNDS" {
				t.Fatalf("seq %d: %v", 2+i, results[i])
			}
		default:
			t.Fatalf("seq %d: unexpected decision %v", 2+i, results[i]["decision"])
		}
		if ba := results[i]["balance_after"].(float64); ba < 0 {
			t.Fatalf("negative balance: %v", results[i])
		}
	}
	if approvals != 10 {
		t.Fatalf("approvals = %d, want 10", approvals)
	}
}

func TestSessionIsolation(t *testing.T) {
	srv, _ := testServer(t)
	url := srv.URL
	cfgA := mkConfig(1000, 150, 5, mkRuleset("A"))
	cfgB := mkConfig(7000, 150, 5, mkRuleset("B"))
	if st, body := postEv(t, url, startEv("ISO-A", cfgA)); st != 200 {
		t.Fatalf("A: %d %v", st, body)
	}
	if st, body := postEv(t, url, startEv("ISO-B", cfgB)); st != 200 {
		t.Fatalf("B: %d %v", st, body)
	}

	var wg sync.WaitGroup
	wg.Add(2)
	var ba, bb map[string]any
	go func() {
		defer wg.Done()
		_, ba = postEv(t, url, transferEv("ISO-A", 2, tsMin(1), 400, "X-1", nil))
	}()
	go func() {
		defer wg.Done()
		_, bb = postEv(t, url, transferEv("ISO-B", 2, tsMin(1), 400, "X-1", nil))
	}()
	wg.Wait()
	if ba["balance_after"].(float64) != 600 || bb["balance_after"].(float64) != 6600 {
		t.Fatalf("isolation lost: A=%v B=%v", ba["balance_after"], bb["balance_after"])
	}

	// A duplicate in one session does not disturb the other.
	_, dup := postEv(t, url, transferEv("ISO-A", 2, tsMin(1), 400, "X-1", nil))
	if dup["balance_after"].(float64) != 600 {
		t.Fatalf("duplicate: %v", dup)
	}
}

func TestHealth(t *testing.T) {
	srv, _ := testServer(t)
	resp, err := http.Get(srv.URL + "/health")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || string(b) != `{"status":"ok"}` {
		t.Fatalf("health: %d %s", resp.StatusCode, b)
	}
}

func TestSessionStartCompileFailure(t *testing.T) {
	// section 1.8: failed SESSION_START returns 422, takes seq turn, session exists
	// with config/accounts but no rules; later events get the ruleset default.
	srv, _ := testServer(t)
	url := srv.URL

	badRules := map[string]any{"version": "R1", "default": map[string]any{"decision": "APPROVE", "reason": "NONE"},
		"rules": []any{map[string]any{"id": "R-BAD", "priority": 1, "enabled": true, "text": "this has no decision phrase at all"}}}
	st, body := postEv(t, url, startEv("SSBAD", mkConfig(1000, 150, 5, badRules)))
	wantErr(t, st, body, 422, "COMPILATION_FAILED")

	// duplicate of failed SESSION_START gets same 422
	st, body = postEv(t, url, startEv("SSBAD", mkConfig(1000, 150, 5, badRules)))
	wantErr(t, st, body, 422, "COMPILATION_FAILED")

	// session exists and default applies
	st, body = postEv(t, url, transferEv("SSBAD", 2, t0, 100, "X-1", nil))
	if st != 200 || body["decision"] != "APPROVE" || fmt.Sprint(body["balance_after"]) != "900" {
		t.Fatalf("default after failed session start: %d %v", st, body)
	}
}

func TestVerdictEdgeCases(t *testing.T) {
	srv, _ := testServer(t)
	url := srv.URL
	rs := mkRuleset("V1", map[string]any{
		"id": "R-H", "priority": 1, "enabled": true,
		"text": "If the amount is 1 or more, then hold it for the analysts as an account takeover, and keep checking the rest.",
	})
	// capacity 0: step 5 downgrades HOLD to APPROVE/HOLD_CAPACITY_EXCEEDED (not a real hold)
	if st, body := postEv(t, url, startEv("V", mkConfig(1000, 150, 0, rs))); st != 200 {
		t.Fatalf("start: %d %v", st, body)
	}
	st, body := postEv(t, url, transferEv("V", 2, t0, 100, "X-1", nil))
	if st != 200 || body["decision"] != "APPROVE" {
		t.Fatalf("downgraded: %d %v", st, body)
	}
	// verdict on a non-HOLD has no money effect
	v := map[string]any{"session_id": "V", "seq": int64(3), "type": "ANALYST_VERDICT", "ts": tsMin(1), "received_at": tsMin(1), "ref_seq": int64(2), "verdict": "FRAUD"}
	if st, body := postEv(t, url, v); st != 200 || body["decision"] != "ACK" {
		t.Fatalf("verdict ack: %d %v", st, body)
	}
	st, body = postEv(t, url, transferEv("V", 4, tsMin(2), 100, "X-2", nil))
	if fmt.Sprint(body["balance_after"]) != "800" {
		t.Fatalf("verdict changed balance: %d %v", st, body)
	}
	// unknown ref is ACK, no effect
	v2 := map[string]any{"session_id": "V", "seq": int64(5), "type": "ANALYST_VERDICT", "ts": tsMin(3), "received_at": tsMin(3), "ref_seq": int64(999), "verdict": "LEGIT"}
	if st, body := postEv(t, url, v2); st != 200 || body["decision"] != "ACK" {
		t.Fatalf("unknown ref: %d %v", st, body)
	}
}

func TestHoldCapacityPerHourAndReleaseNoRestore(t *testing.T) {
	srv, _ := testServer(t)
	url := srv.URL
	rs := mkRuleset("V1", map[string]any{
		"id": "R-H", "priority": 1, "enabled": true,
		"text": "If the amount is 1 or more, then hold it for the analysts as an account takeover, and keep checking the rest.",
	})
	t030 := "2026-12-10T00:30:00+06:00"
	t035 := "2026-12-10T00:35:00+06:00"
	t040 := "2026-12-10T00:40:00+06:00"
	t050 := "2026-12-10T00:50:00+06:00"
	t110 := "2026-12-10T01:10:00+06:00"
	if st, body := postEv(t, url, startEv("CAPHR", mkConfig(10000, 150, 1, rs))); st != 200 {
		t.Fatalf("start: %d %v", st, body)
	}
	st, body := postEv(t, url, transferEv("CAPHR", 2, t030, 100, "X-1", nil))
	if body["decision"] != "HOLD" || fmt.Sprint(body["balance_after"]) != "9900" {
		t.Fatalf("first hold: %d %v", st, body)
	}
	st, body = postEv(t, url, transferEv("CAPHR", 3, t035, 100, "X-2", nil))
	if body["decision"] != "APPROVE" || fmt.Sprint(body["balance_after"]) != "9800" {
		t.Fatalf("capacity exceeded: %d %v", st, body)
	}
	rc, _ := body["reason_codes"].([]any)
	if len(rc) != 1 || rc[0] != "HOLD_CAPACITY_EXCEEDED" {
		t.Fatalf("reason: %v", body)
	}
	// FRAUD releases reserve but does NOT restore hour capacity
	verd := map[string]any{"session_id": "CAPHR", "seq": int64(4), "type": "ANALYST_VERDICT", "ts": t040, "received_at": t040, "ref_seq": int64(2), "verdict": "FRAUD"}
	postEv(t, url, verd)
	st, body = postEv(t, url, transferEv("CAPHR", 5, t050, 100, "X-3", nil))
	if body["decision"] != "APPROVE" || fmt.Sprint(body["balance_after"]) != "9800" {
		t.Fatalf("release must not restore capacity: %d %v", st, body)
	}
	// next Dhaka hour has fresh capacity
	st, body = postEv(t, url, transferEv("CAPHR", 6, t110, 100, "X-4", nil))
	if body["decision"] != "HOLD" || fmt.Sprint(body["balance_after"]) != "9700" {
		t.Fatalf("new hour should have capacity: %d %v", st, body)
	}
}

func TestFraudVerdictMarksPayeeRegardlessOfDecision(t *testing.T) {
	srv, _ := testServer(t)
	url := srv.URL
	rs := mkRuleset("V1")
	if st, body := postEv(t, url, startEv("FM", mkConfig(10000, 150, 0, rs))); st != 200 {
		t.Fatalf("start: %d %v", st, body)
	}
	// approved transfer to X-771
	st, body := postEv(t, url, transferEv("FM", 2, t0, 100, "X-771", nil))
	if body["decision"] != "APPROVE" {
		t.Fatalf("seq2: %d %v", st, body)
	}
	// FRAUD verdict on approved transfer marks payee (no money effect)
	verd := map[string]any{"session_id": "FM", "seq": int64(3), "type": "ANALYST_VERDICT", "ts": tsMin(1), "received_at": tsMin(1), "ref_seq": int64(2), "verdict": "FRAUD"}
	postEv(t, url, verd)
	// ruleset that reads confirmed_fraud
	rs2 := mkRuleset("V2", map[string]any{
		"id": "R-F", "priority": 1, "enabled": true,
		"text": "Decline it as mule activity when the payee has been confirmed as a fraudster, and keep checking the rest.",
	})
	upd := map[string]any{"session_id": "FM", "seq": int64(4), "type": "RULES_UPDATE", "ts": tsMin(2), "received_at": tsMin(2), "rules": rs2}
	postEv(t, url, upd)
	st, body = postEv(t, url, transferEv("FM", 5, tsMin(3), 100, "X-771", nil))
	if body["decision"] != "DECLINE" {
		t.Fatalf("confirmed fraud should decline: %d %v", st, body)
	}
	facts, _ := body["facts"].(map[string]any)
	if facts["counterparty.confirmed_fraud"] != true {
		t.Fatalf("fact missing: %v", facts)
	}
}
