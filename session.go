package main

import (
	"bytes"
	"time"

	"nightwatch/rules"
)

// ---------- session state ----------

type Config struct {
	NightStart   int64
	NightEnd     int64
	HoldCapacity int
	GapMS        int
	GapTimeout   time.Duration
}

type Account struct {
	Balance  int64 // opening balance plus credits minus finalised debits
	Reserved int64 // open holds
}

func (a *Account) Available() int64 { return a.Balance - a.Reserved }

type Event struct {
	Seq  int64
	Type string
	TS   int64
	M    map[string]any
}

type Stored struct {
	Status int
	Body   []byte
	Canon  []byte
}

type Hold struct {
	Amount     int64
	Account    string
	InternalTo string
	Kind       string
	Open       bool
}

type call struct {
	seq   int64
	ev    *Event
	canon []byte
	done  chan result
}

type result struct {
	status int
	body   []byte
}

func (c *call) reply(status int, body []byte) {
	c.done <- result{status: status, body: body}
}

type factResult struct {
	v  any
	ok bool
}

type evalCtx struct {
	s     *Session
	ev    *Event
	cache map[string]factResult
}

type Session struct {
	id       string
	cfg      Config
	accounts map[string]*Account

	rs          *rules.Ruleset
	defDecision string
	defReason   string

	history      []*Event
	responses    map[int64]*Stored
	holds        map[int64]*Hold
	frozen       map[string]bool
	fraudPayees  map[string]bool
	holdsPerHour map[int64]int

	in chan *call

	next   int64
	buffer map[int64][]*call
	armed  bool
	timer  *time.Timer
	timerC <-chan time.Time
}

func newSession(id string, cfg Config, accounts map[string]*Account) *Session {
	s := &Session{
		id:           id,
		cfg:          cfg,
		accounts:     accounts,
		defDecision:  "APPROVE",
		defReason:    "NONE",
		responses:    map[int64]*Stored{},
		holds:        map[int64]*Hold{},
		frozen:       map[string]bool{},
		fraudPayees:  map[string]bool{},
		holdsPerHour: map[int64]int{},
		in:           make(chan *call, 64),
		next:         1,
		buffer:       map[int64][]*call{},
	}
	go s.run()
	return s
}

// submit hands one validated event to the session actor and waits for the
// response that belongs to its seq. The 8 s HTTP budget is respected by giving
// up well before it.
func (s *Session) submit(ev *Event, canon []byte) result {
	c := &call{seq: ev.Seq, ev: ev, canon: canon, done: make(chan result, 1)}
	deadline := time.Now().Add(7500 * time.Millisecond)

	st := time.NewTimer(time.Until(deadline))
	select {
	case s.in <- c:
		st.Stop()
	case <-st.C:
		return result{status: 503, body: errBody("TIMEOUT")}
	}

	rt := time.NewTimer(time.Until(deadline))
	defer rt.Stop()
	select {
	case r := <-c.done:
		return r
	case <-rt.C:
		return result{status: 503, body: errBody("TIMEOUT")}
	}
}

func (s *Session) run() {
	for {
		select {
		case c := <-s.in:
			s.arrive(c)
		case <-s.timerC:
			s.timerC = nil
			s.armed = false
			s.giveUp()
		}
	}
}

func (s *Session) arrive(c *call) {
	if c.seq < s.next {
		s.duplicate(c)
		return
	}
	if c.seq == s.next {
		s.deliverSeq(s.next, []*call{c})
		s.drain()
		s.rearm()
		return
	}

	if list, ok := s.buffer[c.seq]; ok {
		if bytes.Equal(list[0].canon, c.canon) {
			s.buffer[c.seq] = append(list, c)
		} else {
			c.reply(409, errBody("PAYLOAD_MISMATCH"))
		}
		return
	}
	s.buffer[c.seq] = []*call{c}
	s.rearm()
}

func (s *Session) duplicate(c *call) {
	if st, ok := s.responses[c.seq]; ok {
		if bytes.Equal(st.Canon, c.canon) {
			c.reply(st.Status, st.Body)
		} else {
			c.reply(409, errBody("PAYLOAD_MISMATCH"))
		}
		return
	}
	c.reply(409, errBody("STALE_SEQ"))
}

func (s *Session) deliverSeq(seq int64, calls []*call) {
	status, body := s.process(calls[0].ev)
	s.responses[seq] = &Stored{Status: status, Body: body, Canon: calls[0].canon}
	calls[0].reply(status, body)
	for _, d := range calls[1:] {
		d.reply(status, body)
	}
	s.next = seq + 1
}

func (s *Session) drain() {
	for {
		calls, ok := s.buffer[s.next]
		if !ok {
			return
		}
		delete(s.buffer, s.next)
		s.deliverSeq(s.next, calls)
	}
}

func (s *Session) giveUp() {
	min := int64(-1)
	for seq := range s.buffer {
		if min < 0 || seq < min {
			min = seq
		}
	}
	if min < 0 {
		return
	}
	if min > s.next {
		// Every seq below the smallest buffered one is lost.
		s.next = min
	}
	s.drain()
	s.rearm()
}

func (s *Session) rearm() {
	min := int64(-1)
	for seq := range s.buffer {
		if min < 0 || seq < min {
			min = seq
		}
	}
	if min < 0 || min <= s.next {
		if s.timer != nil {
			s.timer.Stop()
			s.timer = nil
		}
		s.timerC = nil
		s.armed = false
		return
	}
	if s.armed {
		return
	}
	d := s.cfg.GapTimeout
	if d <= 0 {
		d = 1500 * time.Millisecond
	}
	s.timer = time.NewTimer(d)
	s.timerC = s.timer.C
	s.armed = true
}

// ---------- config parsing ----------

func intOf(v any) int64 {
	if i, ok := v.(int64); ok {
		return i
	}
	return 0
}

func parseConfig(m map[string]any) (Config, map[string]*Account) {
	var c Config
	if v, ok := lookupStr(m, "night_start"); ok {
		c.NightStart, _ = parseTS(v)
	}
	if v, ok := lookupStr(m, "night_end"); ok {
		c.NightEnd, _ = parseTS(v)
	}
	c.HoldCapacity = int(intOf(m["hold_capacity_per_hour"]))
	c.GapMS = int(intOf(m["gap_timeout_ms"]))
	if c.GapMS <= 0 {
		c.GapMS = 1500
	}
	c.GapTimeout = time.Duration(c.GapMS) * time.Millisecond

	accounts := map[string]*Account{}
	if arr, ok := m["accounts"].([]any); ok {
		for _, a := range arr {
			am, ok := a.(map[string]any)
			if !ok {
				continue
			}
			id, ok := lookupStr(am, "account_id")
			if !ok {
				continue
			}
			accounts[id] = &Account{Balance: intOf(am["balance"])}
		}
	}
	return c, accounts
}
