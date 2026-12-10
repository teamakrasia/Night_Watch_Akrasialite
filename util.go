package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ---------- JSON ----------

// decodeObject parses one JSON object, keeping whole numbers as int64.
func decodeObject(b []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("trailing data")
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("not a JSON object")
	}
	return normalize(m).(map[string]any), nil
}

func normalize(v any) any {
	switch x := v.(type) {
	case json.Number:
		s := x.String()
		if !strings.ContainsAny(s, ".eE") {
			if i, err := x.Int64(); err == nil {
				return i
			}
		}
		if f, err := x.Float64(); err == nil {
			return f
		}
		return s
	case map[string]any:
		for k, vv := range x {
			x[k] = normalize(vv)
		}
		return x
	case []any:
		for i := range x {
			x[i] = normalize(x[i])
		}
		return x
	}
	return v
}

func jsonBytes(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		return []byte(`{"error":"INTERNAL"}`)
	}
	return b
}

// ---------- time ----------

var tsRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\+06:00$`)

func parseTS(s string) (int64, bool) {
	if !tsRe.MatchString(s) {
		return 0, false
	}
	t, err := time.Parse("2006-01-02T15:04:05-07:00", s)
	if err != nil {
		return 0, false
	}
	return t.Unix(), true
}

func parseDate(s string) (int64, bool) {
	if len(s) != 10 {
		return 0, false
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return 0, false
	}
	return t.Unix() / 86400, true
}

const dhakaOffset = 6 * 3600

func floorDiv(a, b int64) int64 {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}

func dhakaHour(ts int64) int64 {
	return floorDiv(ts+dhakaOffset, 3600) % 24
}

func dhakaHourBucket(ts int64) int64 {
	return floorDiv(ts+dhakaOffset, 3600)
}

func dhakaDay(ts int64) int64 {
	return floorDiv(ts+dhakaOffset, 86400)
}

// ---------- map helpers ----------

func lookup(m map[string]any, path string) (any, bool) {
	var cur any = m
	for _, p := range strings.Split(path, ".") {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		cur, ok = mm[p]
		if !ok {
			return nil, false
		}
	}
	if cur == nil {
		return nil, false
	}
	return cur, true
}

func lookupStr(m map[string]any, path string) (string, bool) {
	v, ok := lookup(m, path)
	if !ok {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

func lookupInt(m map[string]any, path string) (int64, bool) {
	v, ok := lookup(m, path)
	if !ok {
		return 0, false
	}
	i, ok := v.(int64)
	return i, ok
}

func asInt(v any) (int64, bool) {
	i, ok := v.(int64)
	return i, ok
}

func asStr(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok
}

func errBody(code string) []byte {
	return []byte(fmt.Sprintf(`{"error":%q}`, code))
}

func atoi(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}

// canonBytes canonicalises an event payload for duplicate detection.
// received_at is transport metadata (the spec says no rule or pipeline step uses
// it and it has no order), so it is excluded from the identity of a delivery.
func canonBytes(m map[string]any) []byte {
	cp := make(map[string]any, len(m))
	for k, v := range m {
		if k == "received_at" {
			continue
		}
		cp[k] = v
	}
	b, err := json.Marshal(cp)
	if err != nil {
		return nil
	}
	return b
}
