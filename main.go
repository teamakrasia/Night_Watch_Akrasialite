package main

import (
	"flag"
	"io"
	"log"
	"net/http"
	"os"
	"time"
)

func writeJSON(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func checkAccounts(s *Session, m map[string]any, typ string) *verr {
	if !isMoney(typ) {
		return nil
	}
	id, _ := lookupStr(m, "account_id")
	if _, ok := s.accounts[id]; !ok {
		return &verr{400, "UNKNOWN_ACCOUNT"}
	}
	if typ == "TRANSFER" {
		if rail, _ := lookupStr(m, "rail"); rail == "INTERNAL" {
			cp, _ := lookupStr(m, "counterparty.account_id")
			if _, ok := s.accounts[cp]; !ok {
				return &verr{400, "UNKNOWN_ACCOUNT"}
			}
		}
	}
	return nil
}

func handleDecide(st *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, 405, errBody("METHOD_NOT_ALLOWED"))
			return
		}
		const maxBodyBytes = 8 << 20
		body, err := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes+1))
		if err != nil {
			writeJSON(w, 400, errBody("MALFORMED_JSON"))
			return
		}
		if len(body) > maxBodyBytes {
			writeJSON(w, 400, errBody("MALFORMED_JSON"))
			return
		}
		m, err := decodeObject(body)
		if err != nil {
			writeJSON(w, 400, errBody("MALFORMED_JSON"))
			return
		}
		if e := validate(m); e != nil {
			writeJSON(w, e.status, errBody(e.code))
			return
		}

		id := m["session_id"].(string)
		seq := m["seq"].(int64)
		typ := m["type"].(string)
		ts, _ := parseTS(m["ts"].(string))

		var sess *Session
		if typ == "SESSION_START" {
			cfg, accounts := parseConfig(m["config"].(map[string]any))
			sess, _ = st.GetOrCreate(id, cfg, accounts)
		} else {
			var ok bool
			sess, ok = st.Get(id)
			if !ok {
				writeJSON(w, 400, errBody("UNKNOWN_SESSION"))
				return
			}
		}

		if e := checkAccounts(sess, m, typ); e != nil {
			writeJSON(w, e.status, errBody(e.code))
			return
		}

		ev := &Event{Seq: seq, Type: typ, TS: ts, M: m}
		res := sess.submit(ev, canonBytes(m))
		writeJSON(w, res.status, res.body)
	}
}

func handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

func main() {
	replay := flag.String("replay", "", "replay a Night 0 JSON file and diff every response")
	flag.Parse()
	if *replay != "" {
		os.Exit(runReplay(*replay))
	}

	st := NewStore()
	mux := http.NewServeMux()
	mux.HandleFunc("/health", handleHealth)
	mux.HandleFunc("/decide", handleDecide(st))

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	log.Printf("Night Watch listening on %s", srv.Addr)
	if err := srv.ListenAndServe(); err != nil {
		log.Fatal(err)
	}
}
