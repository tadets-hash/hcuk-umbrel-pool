package lan

import "testing"

func beta4Local() (map[string]bool, map[int]bool) {
	return map[string]bool{"192.168.50.124": true, "umbrel.local": true},
		map[int]bool{4331: true, 4333: true, 4335: true, 4336: true, 4337: true}
}

func TestParseCGMinerPlainTextPools(t *testing.T) {
	lh, lp := beta4Local()
	txt := []byte("STATUS=S,When=1766450000,Code=7,Msg=3 Pool(s),Description=cgminer 4.11.1|POOL=0,URL=stratum+tcp://ltc.f2pool.com:8888,Status=Alive,Priority=0,Quota=1,Long Poll=N,Getworks=12,Accepted=100,Rejected=1,Works=110,Discarded=0,Stale=0,Get Failures=0,Remote Failures=0,User=hashchaser.Polaris,Last Share Time=0,Diff1 Shares=0,Proxy Type=,Proxy=,Difficulty Accepted=1,Difficulty Rejected=0,Difficulty Stale=0,Last Share Difficulty=1,Has Stratum=true,Stratum Active=true,Stratum URL=ltc.f2pool.com,Has GBT=false,Best Share=1,Pool Rejected%=0,Pool Stale%=0|POOL=1,URL=stratum+tcp://backup:3333,Status=Alive,Stratum Active=false,User=x.y|\x00")
	peers := ParseCGMinerPoolsAny("192.168.50.43", txt, lh, lp)
	if len(peers) != 1 {
		t.Fatalf("want 1 peer, got %+v", peers)
	}
	if peers[0].Name != "Polaris" || peers[0].PoolLabel != "ltc.f2pool.com" || peers[0].Ticker != "LTC/DOGE" || peers[0].Source != "cgminer-text" {
		t.Fatalf("unexpected peer %+v", peers[0])
	}

	// JSON still works through the Any parser (with trailing NUL)
	js := []byte("{\"STATUS\":[{\"STATUS\":\"S\"}],\"POOLS\":[{\"POOL\":0,\"URL\":\"stratum+tcp://dgb-sha.solopool.org:8004\",\"User\":\"dgb1.Rig\",\"Status\":\"Alive\",\"Stratum Active\":true}]}\x00")
	peers = ParseCGMinerPoolsAny("192.168.50.60", js, lh, lp)
	if len(peers) != 1 || peers[0].Ticker != "DGB" {
		t.Fatalf("json via Any parser failed: %+v", peers)
	}

	// Miner pointing at our own pool is not a distant peer
	own := []byte("STATUS=S|POOL=0,URL=stratum+tcp://192.168.50.124:4333,Status=Alive,Stratum Active=true,User=bc1q.Nano|")
	if peers := ParseCGMinerPoolsAny("192.168.50.61", own, lh, lp); len(peers) != 0 {
		t.Fatalf("own pool should be skipped: %+v", peers)
	}
}

func TestParseGoldshellBraiinsAntminerPools(t *testing.T) {
	lh, lp := beta4Local()

	gold := []byte("[{\"url\":\"stratum+tcp://btc.goldshell.com:3333\",\"user\":\"acct.KDBox\",\"pass\":\"123\",\"dragid\":0},{\"url\":\"\",\"user\":\"\",\"pass\":\"\"}]")
	peers := ParseGenericPoolsJSON("192.168.50.70", gold, "goldshell", "Goldshell", lh, lp)
	if len(peers) != 1 || peers[0].PoolLabel != "btc.goldshell.com" || peers[0].Ticker != "BTC" || peers[0].Name != "KDBox" {
		t.Fatalf("goldshell parse failed: %+v", peers)
	}

	braiins := []byte("[{\"uid\":1,\"url\":\"stratum2+tcp://v2.stratum.braiins.com:3336\",\"user\":\"hashchaser.S19\",\"active\":true,\"alive\":true},{\"url\":\"stratum+tcp://backup.pool:3333\",\"user\":\"a.b\",\"active\":false}]")
	peers = ParseGenericPoolsJSON("192.168.50.71", braiins, "braiins", "Braiins/VNish/LuxOS", lh, lp)
	if len(peers) != 1 || peers[0].PoolLabel != "v2.stratum.braiins.com" || peers[0].Source != "braiins" {
		t.Fatalf("braiins parse failed: %+v", peers)
	}

	lux := []byte("{\"POOLS\":[{\"url\":\"stratum+tcp://xec.pool.example:3333\",\"user\":\"ecash:qq.Lux\",\"status\":\"Alive\",\"active\":true}]}")
	peers = ParseGenericPoolsJSON("192.168.50.72", lux, "braiins", "LuxOS", lh, lp)
	if len(peers) != 1 || peers[0].Ticker != "XEC" {
		t.Fatalf("luxos parse failed: %+v", peers)
	}

	ant := []byte("{\"STATUS\":{\"STATUS\":\"S\"},\"POOLS\":[{\"index\":0,\"url\":\"stratum+tcp://btc.viabtc.io:3333\",\"user\":\"hc.Ant1\",\"status\":\"Alive\"}]}")
	peers = ParseGenericPoolsJSON("192.168.50.73", ant, "antminer-http", "Antminer", lh, lp)
	if len(peers) != 1 || peers[0].PoolLabel != "btc.viabtc.io" || peers[0].Name != "Ant1" {
		t.Fatalf("antminer cgi parse failed: %+v", peers)
	}

	// Separate host + port fields (Goldshell style variants)
	split := []byte("[{\"pool\":\"x\",\"url\":\"bch.example.org\",\"port\":\"3333\",\"user\":\"a.Gs\"}]")
	peers = ParseGenericPoolsJSON("192.168.50.74", split, "goldshell", "Goldshell", lh, lp)
	if len(peers) != 1 || peers[0].Ticker != "BCH" {
		t.Fatalf("split host/port parse failed: %+v", peers)
	}

	if peers := ParseGenericPoolsJSON("192.168.50.75", []byte("<html>login</html>"), "x", "x", lh, lp); len(peers) != 0 {
		t.Fatalf("non-json should yield no peers")
	}
}
