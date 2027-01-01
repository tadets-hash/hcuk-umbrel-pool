package stratum

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestNewWorkReachesMinerWhileDatabaseWriteIsBlocked(t *testing.T) {
	users := map[string]string{
		"btc": "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4",
		"bch": "bitcoincash:qqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqfnhks603",
		"dgb": "dgb1qw508d6qejxtdg4y5r3zarvary0c5xw7kmudfnm",
	}
	for _, coin := range []string{"btc", "bch", "dgb"} {
		t.Run(coin, func(t *testing.T) {
			eng := holdTestEngine(t, coin)
			eng.applyFetchedTemplate(testTemplate(600), "poll", time.Now())
			if !eng.waitTemplateCache(3 * time.Second) {
				t.Fatal("initial cache write did not finish")
			}
			addr := startHoldListener(t, eng)
			conn, err := net.DialTimeout("tcp", addr.String(), 2*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			r := bufio.NewReader(conn)
			fmt.Fprintf(conn, "{\"id\":1,\"method\":\"mining.subscribe\",\"params\":[\"cache-test/1.0\"]}\n")
			if _, err := readSV1(t, r, conn, 3*time.Second); err != nil {
				t.Fatalf("subscribe: %v", err)
			}
			fmt.Fprintf(conn, "{\"id\":2,\"method\":\"mining.authorize\",\"params\":[%q,\"x\"]}\n", users[coin]+".AsyncRig")
			auth, err := readSV1(t, r, conn, 3*time.Second)
			if err != nil || auth["result"] != true {
				t.Fatalf("authorize: %v %v", auth, err)
			}
			if waitNotify(t, r, conn, 3*time.Second) == nil {
				t.Fatal("miner got no initial work")
			}

			raw, err := sql.Open("sqlite", filepath.Join(eng.cfg.DataDir, "hcuk-pool.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer raw.Close()
			raw.SetMaxOpenConns(1)
			if _, err := raw.Exec("BEGIN IMMEDIATE"); err != nil {
				t.Fatal(err)
			}
			released := false
			release := func() {
				if !released {
					released = true
					_, _ = raw.Exec("ROLLBACK")
				}
			}
			defer release()

			done := make(chan struct{})
			go func() {
				defer close(done)
				for h := int64(601); h <= 603; h++ {
					eng.applyFetchedTemplate(testTemplate(h), "zmq", time.Now())
				}
			}()
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Fatal("template changes blocked by a database write lock")
			}
			if waitNotify(t, r, conn, 3*time.Second) == nil {
				t.Fatal("miner did not receive new work while database write was blocked")
			}
			release()
			if !eng.waitTemplateCache(3 * time.Second) {
				t.Fatal("cache write did not finish after database was released")
			}
			saved, ok := eng.db.GetMeta(eng.lastTemplateMetaKey())
			if !ok {
				t.Fatal("no saved template")
			}
			var rec cachedTemplateRecord
			if err := json.Unmarshal([]byte(saved), &rec); err != nil || rec.Tpl == nil || rec.Tpl.Height != 603 {
				t.Fatalf("newest template was not saved: %+v, err %v", rec.Tpl, err)
			}
		})
	}
}
