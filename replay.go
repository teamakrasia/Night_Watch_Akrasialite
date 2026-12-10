package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"sync"
)

// replay.go is a developer convenience: it runs a Night 0-style JSON file
// (deliveries with the exact expected response) against the real handlers and
// diffs every field. `nightwatch -replay Night_Watch_Night_0.json` exits 0 when
// the night matches. It is intentionally not part of the request path.

type replayDelivery struct {
	Event  map[string]any `json:"event"`
	Status int            `json:"status"`
	Body   map[string]any `json:"body"`
	Wave   string         `json:"wave"`
}

func loadReplay(path string) ([]replayDelivery, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var nf struct {
		Deliveries []replayDelivery `json:"deliveries"`
	}
	if err := json.Unmarshal(b, &nf); err != nil {
		return nil, err
	}
	return nf.Deliveries, nil
}

func replayPost(url string, ev map[string]any) (int, map[string]any) {
	b, _ := json.Marshal(ev)
	resp, err := http.Post(url+"/decide", "application/json", bytes.NewReader(b))
	if err != nil {
		return -1, map[string]any{"transport_error": err.Error()}
	}
	defer resp.Body.Close()
	rb, _ := io.ReadAll(resp.Body)
	var m map[string]any
	if err := json.Unmarshal(rb, &m); err != nil {
		return resp.StatusCode, map[string]any{"raw": string(rb)}
	}
	return resp.StatusCode, m
}

func seqOf(ev map[string]any) int {
	if f, ok := ev["seq"].(float64); ok {
		return int(f)
	}
	return 0
}

func runReplay(path string) int {
	deliveries, err := loadReplay(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "replay: %v\n", err)
		return 2
	}

	st := NewStore()
	mux := http.NewServeMux()
	mux.HandleFunc("/health", handleHealth)
	mux.HandleFunc("/decide", handleDecide(st))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	failed := 0
	for i := 0; i < len(deliveries); {
		j := i + 1
		if deliveries[i].Wave == "ooo" {
			for j < len(deliveries) && deliveries[j].Wave == "ooo" {
				j++
			}
		}
		group := append([]replayDelivery(nil), deliveries[i:j]...)
		// A wave is in flight together; send the later seq first so the engine
		// actually has to re-order (the expected answers stay the same).
		sort.SliceStable(group, func(a, b int) bool { return seqOf(group[a].Event) > seqOf(group[b].Event) })

		var wg sync.WaitGroup
		gotStatus := make([]int, len(group))
		gotBody := make([]map[string]any, len(group))
		for k := range group {
			wg.Add(1)
			go func(k int) {
				defer wg.Done()
				gotStatus[k], gotBody[k] = replayPost(srv.URL, group[k].Event)
			}(k)
		}
		wg.Wait()

		for k, d := range group {
			seq := seqOf(d.Event)
			want := map[string]any{}
			for key, v := range d.Body {
				want[key] = v
			}
			delete(want, "explanation")
			delete(gotBody[k], "explanation")
			ok := gotStatus[k] == d.Status && equalJSON(gotBody[k], want)
			if ok {
				fmt.Printf("seq %d %-14s ok\n", seq, d.Event["type"])
				continue
			}
			failed++
			fmt.Printf("seq %d %-14s FAIL status=%d want=%d\n", seq, d.Event["type"], gotStatus[k], d.Status)
			fmt.Printf("  got  %s\n", mustJSON(gotBody[k]))
			fmt.Printf("  want %s\n", mustJSON(want))
		}
		i = j
	}

	if failed > 0 {
		fmt.Printf("replay: %d delivery(s) differ\n", failed)
		return 1
	}
	fmt.Printf("replay: all %d deliveries match\n", len(deliveries))
	return 0
}

func equalJSON(a, b any) bool {
	ab, _ := json.Marshal(a)
	bb, _ := json.Marshal(b)
	return bytes.Equal(ab, bb)
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
