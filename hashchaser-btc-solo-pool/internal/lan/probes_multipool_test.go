package lan

import "testing"

func testLocalPoolMaps() (map[string]bool, map[int]bool) {
	return map[string]bool{"192.168.50.124": true, "umbrel.local": true},
		map[int]bool{4331: true, 4333: true, 4335: true, 4336: true, 4337: true}
}

func TestParseCYDStatus(t *testing.T) {
	lh, lp := testLocalPoolMaps()
	body := []byte(`{"version":"V1.6.2","state":"mining","pool":{"address":"stratum.directpool.io","port":3333,"backup":false,"subscribed":true,"authorized":true},"hcukos":"v0.1.0-beta.2","board":"CYD 2-USB","board_id":"ESP32_2432S028_2USB"}`)
	peers := ParseCYDStatus("192.168.50.12", body, lh, lp)
	if len(peers) != 1 {
		t.Fatalf("expected 1 peer, got %d", len(peers))
	}
	p := peers[0]
	if p.PoolLabel != "directpool.io" || p.PoolURL != "stratum.directpool.io:3333" || p.Model != "CYD 2-USB" || p.Source != "cyd" {
		t.Fatalf("unexpected CYD peer: %+v", p)
	}
	if len(p.AllPools) != 1 || p.AllPools[0].Host != "stratum.directpool.io" || p.AllPools[0].Port != 3333 {
		t.Fatalf("unexpected CYD AllPools: %+v", p.AllPools)
	}
	// CYD pointing at Schedar local pool should be filtered out
	localBody := []byte(`{"pool":{"address":"192.168.50.124","port":4331},"board":"CYD 2-USB"}`)
	if got := ParseCYDStatus("192.168.50.12", localBody, lh, lp); len(got) != 0 {
		t.Fatalf("expected local CYD to be ignored, got %+v", got)
	}
}

func TestParseHarloPoolsPrimaryAndBackup(t *testing.T) {
	lh, lp := testLocalPoolMaps()
	// Maia: active_endpoint == "primary" -> eu.harlolabs.com:3333
	maia := []byte(`{"pools":[{"slot":1,"configured":true,"percent":100,"connected":true,"host":"eu.harlolabs.com","port":3333,"user":"HashChaserUK.Maia","active_endpoint":"primary","backup":{"configured":true,"host":"stratum.directpool.io","port":3335,"user":"16sqamJTuvRzMtNPRxCgwZbegBVcWpVA2.Maia"},"effective_percent":100},{"slot":2,"configured":false,"connected":false,"active_endpoint":"offline"}]}`)
	mp := ParseHarloPools("192.168.50.197", maia, lh, lp)
	if len(mp) != 1 || mp[0].PoolLabel != "eu.harlolabs.com" || mp[0].Name != "Maia" || mp[0].AllPools[0].Percent != 100 {
		t.Fatalf("unexpected Maia peer: %+v", mp)
	}

	// Aurora: active_endpoint == "backup" -> must use backup eu.harlolabs.com:3333, NOT primary 192.168.50.250:12345
	aurora := []byte(`{"pools":[{"slot":1,"configured":true,"percent":100,"connected":true,"host":"192.168.50.250","port":12345,"user":"17EPi32vLqFF9V4AQP8AUS73HumZvj1L2x.Aurora","active_endpoint":"backup","backup":{"configured":true,"host":"eu.harlolabs.com","port":3333,"user":"HashChaserUK.Aurora"},"effective_percent":100}]}`)
	ap := ParseHarloPools("192.168.50.119", aurora, lh, lp)
	if len(ap) != 1 || ap[0].PoolLabel != "eu.harlolabs.com" || ap[0].PoolURL != "eu.harlolabs.com:3333" || ap[0].Name != "Aurora" {
		t.Fatalf("expected Aurora backup endpoint, got: %+v", ap)
	}

	// Dual-pool HarloLabs (50% Schedar + 50% HarloLabs)
	dual := []byte(`{"pools":[{"slot":1,"configured":true,"percent":50,"effective_percent":50,"connected":true,"host":"192.168.50.124","port":4333,"user":"bc1qtest.Maia","active_endpoint":"primary"},{"slot":2,"configured":true,"percent":50,"effective_percent":50,"connected":true,"host":"eu.harlolabs.com","port":3333,"user":"HashChaserUK.Maia","active_endpoint":"primary"}]}`)
	dp := ParseHarloPools("192.168.50.197", dual, lh, lp)
	if len(dp) != 1 || dp[0].PoolLabel != "eu.harlolabs.com" || len(dp[0].AllPools) != 2 {
		t.Fatalf("expected 1 external peer with 2 AllPools, got: %+v", dp)
	}
	if !dp[0].AllPools[0].IsLocalPool || dp[0].AllPools[1].IsLocalPool {
		t.Fatalf("expected slot 1 local and slot 2 external: %+v", dp[0].AllPools)
	}
}

func TestParseThorPoolsPrimaryAndBackup(t *testing.T) {
	lh, lp := testLocalPoolMaps()
	// Procyon primary enabled (using_backup: false)
	procyon := []byte(`{"pools":[{"id":"1","slot":0,"enabled":true,"using_backup":false,"backup":{"enabled":true,"host":"eu.harlolabs.com","port":3333,"worker":"HashChaserUK.Procyon"},"host":"192.168.50.250","port":4567,"worker":"16sqamJTuvRzMtNPRxCgwZbegBVcWpVA2.Procyon","weight":100,"state":4},{"id":"2","slot":1,"enabled":false,"using_backup":false,"host":"eu.harlolabs.com","port":8888,"worker":"HashChaserUK.Procyon","weight":100,"state":0}]}`)
	pp := ParseThorPools("192.168.50.90", procyon, lh, lp)
	if len(pp) != 1 || pp[0].PoolURL != "192.168.50.250:4567" || pp[0].Name != "Procyon" || pp[0].Source != "thor" {
		t.Fatalf("unexpected Procyon primary peer: %+v", pp)
	}

	// Procyon with using_backup: true -> selects backup eu.harlolabs.com:3333
	procyonBak := []byte(`{"pools":[{"id":"1","slot":0,"enabled":true,"using_backup":true,"backup":{"enabled":true,"host":"eu.harlolabs.com","port":3333,"worker":"HashChaserUK.Procyon"},"host":"192.168.50.250","port":4567,"worker":"16sqamJTuvRzMtNPRxCgwZbegBVcWpVA2.Procyon","weight":100,"state":4}]}`)
	pb := ParseThorPools("192.168.50.90", procyonBak, lh, lp)
	if len(pb) != 1 || pb[0].PoolURL != "eu.harlolabs.com:3333" || pb[0].PoolLabel != "eu.harlolabs.com" {
		t.Fatalf("expected Procyon backup endpoint, got: %+v", pb)
	}
}

func TestParseCGMinerMultiPoolOrderings(t *testing.T) {
	lh, lp := testLocalPoolMaps()
	// Ordering A: DirectPool first, Schedar second
	directFirst := []byte(`{"POOLS":[{"URL":"stratum+tcp://stratum.directpool.io:3333","User":"bc1qtest.AvalonQ","Status":"Alive","Stratum Active":true,"Priority":0,"Quota":50},{"URL":"stratum+tcp://192.168.50.124:4333","User":"bc1qtest.AvalonQ","Status":"Alive","Stratum Active":true,"Priority":1,"Quota":50}]}`)
	pA := ParseCGMinerPoolsAny("192.168.50.88", directFirst, lh, lp)
	if len(pA) != 1 || pA[0].PoolLabel != "directpool.io" || len(pA[0].AllPools) != 2 {
		t.Fatalf("DirectPool-first failed: %+v", pA)
	}

	// Ordering B: Schedar FIRST, DirectPool SECOND -> must STILL emit DirectPool!
	schedarFirst := []byte(`{"POOLS":[{"URL":"stratum+tcp://192.168.50.124:4333","User":"bc1qtest.AvalonQ","Status":"Alive","Stratum Active":true,"Priority":0,"Quota":50},{"URL":"stratum+tcp://stratum.directpool.io:3333","User":"bc1qtest.AvalonQ","Status":"Alive","Stratum Active":true,"Priority":1,"Quota":50}]}`)
	pB := ParseCGMinerPoolsAny("192.168.50.88", schedarFirst, lh, lp)
	if len(pB) != 1 || pB[0].PoolLabel != "directpool.io" || len(pB[0].AllPools) != 2 {
		t.Fatalf("Schedar-first failed: %+v", pB)
	}
	if !pB[0].AllPools[0].IsLocalPool || pB[0].AllPools[1].IsLocalPool {
		t.Fatalf("expected AllPools[0] local and AllPools[1] external: %+v", pB[0].AllPools)
	}
}
