package stratum

import (
	"bufio"
	"fmt"
	"net"
	"testing"
	"time"
)

func dgbUser(worker string) string {
	return "dgb1qw508d6qejxtdg4y5r3zarvary0c5xw7kmudfnm." + worker
}

func waitFor(timeout time.Duration, cond func() bool) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return cond()
}

// A miner that subscribes/authorizes before the first template must be registered
// exactly like a normal session: listed in StratumClients and ActiveMiners, with its
// worker name, both while it waits and after the first template is released to it.
func TestEarlySessionRegisteredBeforeAndAfterFirstTemplate(t *testing.T) {
	eng := holdTestEngine(t, "dgb")
	addr := startHoldListener(t, eng)
	conn, err := net.DialTimeout("tcp", addr.String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	r := bufio.NewReader(conn)
	fmt.Fprintf(conn, "{\"id\":1,\"method\":\"mining.subscribe\",\"params\":[\"early-test/1.0\"]}\n")
	if _, err := readSV1(t, r, conn, 3*time.Second); err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	fmt.Fprintf(conn, "{\"id\":2,\"method\":\"mining.authorize\",\"params\":[%q,\"x\"]}\n", dgbUser("EarlyRig"))
	auth, err := readSV1(t, r, conn, 3*time.Second)
	if err != nil || auth["result"] != true {
		t.Fatalf("authorize before template failed: %v %v", auth, err)
	}
	check := func(stage string) {
		t.Helper()
		ok := waitFor(2*time.Second, func() bool {
			for _, c := range eng.StratumClients() {
				if c.Worker == "EarlyRig" && c.Authorized {
					return true
				}
			}
			return false
		})
		if !ok {
			t.Fatalf("%s: early session missing from StratumClients: %+v", stage, eng.StratumClients())
		}
		found := false
		for _, m := range eng.ActiveMiners("") {
			if m.Worker == "EarlyRig" {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s: early session missing from ActiveMiners: %+v", stage, eng.ActiveMiners(""))
		}
	}
	check("while waiting for first template")
	eng.applyFetchedTemplate(testTemplate(101), "poll", time.Now())
	gotJob := false
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		m, err := readSV1(t, r, conn, time.Until(deadline))
		if err != nil {
			break
		}
		if m["method"] == "mining.notify" {
			gotJob = true
			break
		}
	}
	if !gotJob {
		t.Fatal("early session got no job after first template")
	}
	check("after first template")
}

// Diagnostic: an early session that stays connected without work for a while must
// still be registered when the first template arrives.
func TestEarlySessionStaysRegisteredWhileWaiting(t *testing.T) {
	eng := holdTestEngine(t, "dgb")
	addr := startHoldListener(t, eng)
	conn, err := net.DialTimeout("tcp", addr.String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	r := bufio.NewReader(conn)
	fmt.Fprintf(conn, "{\"id\":1,\"method\":\"mining.subscribe\",\"params\":[\"early-test/1.0\"]}\n")
	readSV1(t, r, conn, 3*time.Second)
	fmt.Fprintf(conn, "{\"id\":2,\"method\":\"mining.authorize\",\"params\":[%q,\"x\"]}\n", dgbUser("WaitRig"))
	readSV1(t, r, conn, 3*time.Second)
	time.Sleep(3 * time.Second)
	t.Logf("clients after 3s wait: %d", len(eng.StratumClients()))
	eng.applyFetchedTemplate(testTemplate(101), "poll", time.Now())
	time.Sleep(500 * time.Millisecond)
	if len(eng.ActiveMiners("")) != 1 {
		t.Fatalf("waiting early session lost: clients=%+v", eng.StratumClients())
	}
}
