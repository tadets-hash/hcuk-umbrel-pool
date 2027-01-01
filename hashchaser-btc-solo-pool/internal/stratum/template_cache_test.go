package stratum

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
)

func saveCacheRecord(t *testing.T, eng *PoolEngine, tpl *bitcoin.BlockTemplate, savedAt time.Time) {
	t.Helper()
	b, err := json.Marshal(cachedTemplateRecord{Coin: eng.Coin(), SavedAt: savedAt.Unix(), Tpl: tpl})
	if err != nil {
		t.Fatal(err)
	}
	if err := eng.db.SetMeta(eng.lastTemplateMetaKey(), string(b)); err != nil {
		t.Fatal(err)
	}
}

func connectAndAuth(t *testing.T, addr net.Addr, worker string) (net.Conn, *bufio.Reader) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr.String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	r := bufio.NewReader(conn)
	fmt.Fprintf(conn, "{\"id\":1,\"method\":\"mining.subscribe\",\"params\":[\"cache-test/1.0\"]}\n")
	if _, err := readSV1(t, r, conn, 3*time.Second); err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	fmt.Fprintf(conn, "{\"id\":2,\"method\":\"mining.authorize\",\"params\":[%q,\"x\"]}\n", dgbUser(worker))
	auth, err := readSV1(t, r, conn, 3*time.Second)
	if err != nil || auth["result"] != true {
		t.Fatalf("authorize: %v %v", auth, err)
	}
	return conn, r
}

func waitNotify(t *testing.T, r *bufio.Reader, conn net.Conn, timeout time.Duration) sv1Line {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		m, err := readSV1(t, r, conn, time.Until(deadline))
		if err != nil {
			return nil
		}
		if m["method"] == "mining.notify" {
			return m
		}
	}
	return nil
}

func activeWorker(eng *PoolEngine, worker string) bool {
	for _, m := range eng.ActiveMiners("") {
		if m.Worker == worker {
			return true
		}
	}
	return false
}

// Restart while the node is still warming up: the saved template is served, so a
// miner connecting before the node answers gets work immediately, is registered,
// and stays registered when the fresh template arrives (same tip or new tip).
func TestCachedTemplateServedWhileNodeWarmsUp(t *testing.T) {
	for _, freshNewTip := range []bool{false, true} {
		t.Run(fmt.Sprintf("fresh_new_tip=%v", freshNewTip), func(t *testing.T) {
			eng := holdTestEngine(t, "dgb")
			cached := testTemplate(200)
			saveCacheRecord(t, eng, cached, time.Now().Add(-2*time.Minute))
			if !eng.restoreCachedTemplate() {
				t.Fatal("cached template was not restored")
			}
			if !eng.cachedTemplatePending() {
				t.Fatal("cached template not marked active")
			}
			if ready, reason := eng.IsStratumReady(); !ready {
				t.Fatalf("stratum not ready with cached template: %s", reason)
			}
			addr := startHoldListener(t, eng)
			conn, r := connectAndAuth(t, addr, "CacheRig")
			defer conn.Close()
			if waitNotify(t, r, conn, 3*time.Second) == nil {
				t.Fatal("miner got no work from the cached template")
			}
			if !waitFor(2*time.Second, func() bool { return activeWorker(eng, "CacheRig") }) {
				t.Fatal("miner on cached template missing from ActiveMiners")
			}
			fresh := testTemplate(200)
			if freshNewTip {
				fresh = testTemplate(201)
			}
			eng.applyFetchedTemplate(fresh, "poll", time.Now())
			if eng.cachedTemplatePending() {
				t.Fatal("cached flag still set after fresh template")
			}
			if freshNewTip {
				m := waitNotify(t, r, conn, 3*time.Second)
				if m == nil {
					t.Fatal("miner did not receive the fresh template on a new tip")
				}
				params, _ := m["params"].([]any)
				if clean, _ := params[8].(bool); !clean {
					t.Fatalf("new tip after cached template should be clean=true: %v", params)
				}
			}
			if !activeWorker(eng, "CacheRig") || len(eng.StratumClients()) != 1 {
				t.Fatalf("miner lost after fresh template: %+v", eng.StratumClients())
			}
		})
	}
}

// A template fetched from the node is saved and can be restored by the next start.
func TestFetchedTemplateIsSavedForNextStart(t *testing.T) {
	eng := holdTestEngine(t, "dgb")
	eng.applyFetchedTemplate(testTemplate(300), "poll", time.Now())
	if !eng.waitTemplateCache(3 * time.Second) {
		t.Fatal("template cache write did not finish")
	}
	raw, ok := eng.db.GetMeta(eng.lastTemplateMetaKey())
	if !ok {
		t.Fatal("fetched template was not saved")
	}
	var rec cachedTemplateRecord
	if err := json.Unmarshal([]byte(raw), &rec); err != nil || rec.Tpl == nil || rec.Tpl.Height != 300 {
		t.Fatalf("bad saved template: %v %s", err, raw)
	}
	next := holdTestEngine(t, "dgb")
	next.db = eng.db
	if !next.restoreCachedTemplate() {
		t.Fatal("next start did not restore the saved template")
	}
	tpl, _, _, _ := next.TemplateState()
	if tpl == nil || tpl.Height != 300 {
		t.Fatalf("restored wrong template: %+v", tpl)
	}
}

// Old, foreign or missing cache entries are ignored, and a node template already
// present is never replaced by the cache.
func TestCachedTemplateGuards(t *testing.T) {
	eng := holdTestEngine(t, "dgb")
	if eng.restoreCachedTemplate() {
		t.Fatal("restored with no saved template")
	}
	saveCacheRecord(t, eng, testTemplate(400), time.Now().Add(-3*time.Hour))
	if eng.restoreCachedTemplate() {
		t.Fatal("restored a template older than the max age")
	}
	b, _ := json.Marshal(cachedTemplateRecord{Coin: "btc", SavedAt: time.Now().Unix(), Tpl: testTemplate(400)})
	eng.db.SetMeta(eng.lastTemplateMetaKey(), string(b))
	if eng.restoreCachedTemplate() {
		t.Fatal("restored a template saved for another coin")
	}
	saveCacheRecord(t, eng, testTemplate(400), time.Now())
	eng.applyFetchedTemplate(testTemplate(401), "poll", time.Now())
	if eng.restoreCachedTemplate() {
		t.Fatal("cache replaced a live node template")
	}
	tpl, _, _, _ := eng.TemplateState()
	if tpl.Height != 401 {
		t.Fatalf("live template changed: %d", tpl.Height)
	}

	ibd := holdTestEngine(t, "dgb")
	saveCacheRecord(t, ibd, testTemplate(400), time.Now())
	ibd.mu.Lock()
	ibd.chainInfo = &bitcoin.BlockchainInfo{InitialBlockDownload: true}
	ibd.mu.Unlock()
	if ibd.restoreCachedTemplate() {
		t.Fatal("cached template served during IBD")
	}
}

// Normal path: node template available before the miner connects.
func TestNormalSessionRegisteredAfterTemplate(t *testing.T) {
	eng := holdTestEngine(t, "dgb")
	eng.applyFetchedTemplate(testTemplate(500), "poll", time.Now())
	addr := startHoldListener(t, eng)
	conn, r := connectAndAuth(t, addr, "NormalRig")
	defer conn.Close()
	if waitNotify(t, r, conn, 3*time.Second) == nil {
		t.Fatal("normal miner got no work")
	}
	if !waitFor(2*time.Second, func() bool { return activeWorker(eng, "NormalRig") }) {
		t.Fatal("normal miner missing from ActiveMiners")
	}
	clients := eng.StratumClients()
	if len(clients) != 1 || clients[0].Worker != "NormalRig" || !clients[0].Authorized {
		t.Fatalf("normal miner missing from StratumClients: %+v", clients)
	}
}
