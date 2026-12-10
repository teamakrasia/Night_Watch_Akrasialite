package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"
)

type delivery struct {
	Event  map[string]any `json:"event"`
	Status int            `json:"status"`
	Body   map[string]any `json:"body"`
	Wave   string         `json:"wave"`
}

type nightFile struct {
	Deliveries []delivery `json:"deliveries"`
}

func loadNight(t *testing.T, path string) nightFile {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			t.Skipf("%s not present (Night 0 file is a companion, not part of the service)", path)
		}
		t.Fatalf("read %s: %v", path, err)
	}
	var nf nightFile
	if err := json.Unmarshal(b, &nf); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return nf
}

type reply struct {
	status int
	body   map[string]any
}

func post(url string, ev map[string]any) reply {
	b, _ := json.Marshal(ev)
	resp, err := http.Post(url+"/decide", "application/json", bytes.NewReader(b))
	if err != nil {
		return reply{status: -1, body: map[string]any{"transport": err.Error()}}
	}
	defer resp.Body.Close()
	rb, _ := io.ReadAll(resp.Body)
	var m map[string]any
	if err := json.Unmarshal(rb, &m); err != nil {
		m = map[string]any{"raw": string(rb)}
	}
	return reply{status: resp.StatusCode, body: m}
}

func check(t *testing.T, seq float64, got reply, d delivery) {
	t.Helper()
	if got.status != d.Status {
		t.Errorf("seq %v: status = %d, want %d", seq, got.status, d.Status)
	}
	want := map[string]any{}
	for k, v := range d.Body {
		want[k] = v
	}
	delete(want, "explanation")
	delete(got.body, "explanation")
	if !reflect.DeepEqual(got.body, want) {
		gb, _ := json.MarshalIndent(got.body, "", "  ")
		wb, _ := json.MarshalIndent(want, "", "  ")
		t.Errorf("seq %v mismatch:\n got %s\nwant %s", seq, gb, wb)
	}
}

func TestNight0Replay(t *testing.T) {
	nf := loadNight(t, "../problem_set/Night_Watch_Night_0.json")
	bySeq := map[float64]delivery{}
	for _, d := range nf.Deliveries {
		bySeq[d.Event["seq"].(float64)] = d
	}

	st := NewStore()
	mux := http.NewServeMux()
	mux.HandleFunc("/health", handleHealth)
	mux.HandleFunc("/decide", handleDecide(st))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	// Groups mimic the grader: seq order, except the one out-of-order wave,
	// whose members are in flight at the same time (stagger <= 100 ms).
	groups := [][]float64{{1}, {2}, {4, 3}, {5}, {6}, {7}}
	for _, g := range groups {
		ch := make([]chan reply, len(g))
		for i, seq := range g {
			ch[i] = make(chan reply, 1)
			d := bySeq[seq]
			go func(i int, seq float64, d delivery) {
				ch[i] <- post(srv.URL, d.Event)
			}(i, seq, d)
		}
		for i, seq := range g {
			check(t, seq, <-ch[i], bySeq[seq])
		}
	}
}
