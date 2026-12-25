package stratum

import (
	"bytes"
	"net"
	"context"
	"encoding/binary"
	"testing"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/storage"

	"github.com/btcsuite/btcd/btcec/v2"
	"github.com/btcsuite/btcd/btcec/v2/schnorr"
)

func TestSV2NoiseProtocolHashMatchesSRI(t *testing.T) {
	// Official SRI constant NOISE_HASHED_PROTOCOL_NAME_CHACHA from noise_sv2/src/lib.rs
	want := [32]byte{
		46, 180, 120, 129, 32, 142, 158, 238, 31, 102, 159, 103, 198, 110, 231, 14,
		169, 234, 136, 9, 13, 80, 63, 232, 48, 220, 75, 200, 62, 41, 191, 16,
	}
	if sv2NoiseHashedProtocolName != want {
		t.Fatalf("hashed protocol name mismatch:\ngot:  %v\nwant: %v", sv2NoiseHashedProtocolName, want)
	}
}

func TestSV2AuthorityPubKeyBase58CheckMatchesSRI(t *testing.T) {
	// Official SRI test vector from sv2-apps/stratum-apps/src/key_utils/keys.rs
	rawCAPub := [32]byte{
		118, 99, 112, 0, 151, 156, 28, 17, 175, 12, 48, 11, 205, 140, 127, 228,
		134, 16, 252, 233, 185, 193, 30, 61, 174, 227, 90, 224, 176, 138, 116, 85,
	}
	wantEncoded := "9bXiEd8boQVhq7WddEcERUL5tyyJVFYdU8th3HfbNXK3Yw6GRXh"
	got := EncodeSV2AuthorityPubKey(rawCAPub)
	if got != wantEncoded {
		t.Fatalf("EncodeSV2AuthorityPubKey mismatch:\ngot:  %s\nwant: %s", got, wantEncoded)
	}
	decoded, err := DecodeSV2AuthorityPubKey(got)
	if err != nil {
		t.Fatalf("DecodeSV2AuthorityPubKey error: %v", err)
	}
	if decoded != rawCAPub {
		t.Fatalf("DecodeSV2AuthorityPubKey roundtrip mismatch")
	}
	// Corrupted checksum must fail
	if _, err := DecodeSV2AuthorityPubKey(wantEncoded[:len(wantEncoded)-1] + "1"); err == nil {
		t.Fatalf("expected checksum error on mutated key")
	}
}

func TestEllSwiftEncodeDecodeAndECDH(t *testing.T) {
	for i := 0; i < 8; i++ {
		privA, err := btcec.NewPrivateKey()
		if err != nil {
			t.Fatal(err)
		}
		privB, err := btcec.NewPrivateKey()
		if err != nil {
			t.Fatal(err)
		}
		ellA, err := EllSwiftEncode(privA)
		if err != nil {
			t.Fatal(err)
		}
		ellB, err := EllSwiftEncode(privB)
		if err != nil {
			t.Fatal(err)
		}
		// Decoded X must match x-only pubkey
		if got := EllSwiftDecodeX(ellA); !bytes.Equal(got[:], schnorr.SerializePubKey(privA.PubKey())) {
			t.Fatalf("ellA decode mismatch")
		}
		if got := EllSwiftDecodeX(ellB); !bytes.Equal(got[:], schnorr.SerializePubKey(privB.PubKey())) {
			t.Fatalf("ellB decode mismatch")
		}
		// ECDH must match symmetrically between Initiator (Party A) and Responder (Party B)
		sA, err := EllSwiftECDH(ellA, ellB, privA, false)
		if err != nil {
			t.Fatal(err)
		}
		sB, err := EllSwiftECDH(ellA, ellB, privB, true)
		if err != nil {
			t.Fatal(err)
		}
		if sA != sB {
			t.Fatalf("ECDH mismatch between party A and party B")
		}
	}
}

func TestSV2NoiseNXHandshakeAndFraming(t *testing.T) {
	authPriv, err := btcec.NewPrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	var authXOnly [32]byte
	copy(authXOnly[:], schnorr.SerializePubKey(authPriv.PubKey()))

	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()

	errCh := make(chan error, 1)
	var srvConn *sv2NoiseConn
	go func() {
		// Simulate server peeking first 6 bytes (just like handleSV2Conn)
		var first6 [6]byte
		if _, err := c2.Read(first6[:]); err != nil {
			errCh <- err
			return
		}
		var err error
		srvConn, err = SV2NoiseResponderHandshake(c2, first6[:], authPriv)
		errCh <- err
	}()

	cliConn, err := SV2NoiseInitiatorHandshake(c1, &authXOnly)
	if err != nil {
		t.Fatalf("initiator handshake failed: %v", err)
	}
	if err := <-errCh; err != nil {
		t.Fatalf("responder handshake failed: %v", err)
	}

	// Test encrypted SV2 frame round-trip including multi-chunk (>65519B) payload
	bigPayload := bytes.Repeat([]byte("HCUK-SV2-NOISE-NX!"), 4000) // 72,000 bytes (> 65519)
	go func() {
		_ = cliConn.WriteSV2Frame(SV2MsgSetupConnection, bigPayload)
	}()
	mt, gotPld, err := srvConn.ReadSV2Frame()
	if err != nil {
		t.Fatalf("srv ReadSV2Frame: %v", err)
	}
	if mt != SV2MsgSetupConnection || !bytes.Equal(gotPld, bigPayload) {
		t.Fatalf("frame roundtrip mismatch: type=%d len=%d", mt, len(gotPld))
	}

	// Wrong authority key must fail verification
	wrongPriv, _ := btcec.NewPrivateKey()
	var wrongXOnly [32]byte
	copy(wrongXOnly[:], schnorr.SerializePubKey(wrongPriv.PubKey()))
	c3, c4 := net.Pipe()
	defer c3.Close()
	defer c4.Close()
	go func() {
		_, _ = SV2NoiseResponderHandshake(c4, nil, authPriv)
	}()
	_ = c3.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := SV2NoiseInitiatorHandshake(c3, &wrongXOnly); err == nil {
		t.Fatalf("expected handshake to fail with wrong authority pubkey")
	}
}

func TestSV2AuthorityKeyPersistenceAcrossRestarts(t *testing.T) {
	dir := t.TempDir()
	db, err := storage.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	cfg := config.Config{}
	e1, err := NewPoolEngine(cfg, db, nil)
	if err != nil {
		t.Fatal(err)
	}
	pub1 := e1.SV2AuthorityPublicKey()
	if pub1 == "" {
		t.Fatalf("expected non-empty SV2 authority pubkey")
	}
	if _, err := DecodeSV2AuthorityPubKey(pub1); err != nil {
		t.Fatalf("invalid encoded pubkey %q: %v", pub1, err)
	}

	e2, err := NewPoolEngine(cfg, db, nil)
	if err != nil {
		t.Fatal(err)
	}
	if pub2 := e2.SV2AuthorityPublicKey(); pub2 != pub1 {
		t.Fatalf("authority pubkey changed across restart: %s != %s", pub2, pub1)
	}
}

func TestSV2NoiseNXEndToEndMiningFlow(t *testing.T) {
	dir := t.TempDir()
	db, err := storage.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	cfg := config.Config{}
	cfg.Network = "regtest"
	eng, err := NewPoolEngine(cfg, db, nil)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &bitcoin.BlockTemplate{
		Version:           0x20000000,
		PreviousBlockHash: "0000000000000000000000000000000000000000000000000000000000000001",
		CoinbaseValue:     312500000,
		Bits:              "1d00ffff",
		Height:            900000,
		CurTime:           1766700000,
	}
	eng.mu.Lock()
	eng.template = tpl
	eng.mu.Unlock()

	authXOnly, err := DecodeSV2AuthorityPubKey(eng.SV2AuthorityPublicKey())
	if err != nil {
		t.Fatalf("DecodeSV2AuthorityPubKey: %v", err)
	}

	cliNet, srvNet := net.Pipe()
	defer cliNet.Close()
	defer srvNet.Close()

	spec := PortSpec{Name: "SV2", Port: 4336, Protocol: "SV2", StartDiff: 0.000001, MinDiff: 0.000001, MaxDiff: 1e12}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go eng.handleSV2Conn(ctx, srvNet, spec)

	nc, err := SV2NoiseInitiatorHandshake(cliNet, &authXOnly)
	if err != nil {
		t.Fatalf("Noise NX initiator handshake failed: %v", err)
	}

	var setupPld [12]byte
	binary.LittleEndian.PutUint16(setupPld[1:3], 2)
	binary.LittleEndian.PutUint16(setupPld[3:5], 2)
	if err := nc.WriteSV2Frame(SV2MsgSetupConnection, setupPld[:]); err != nil {
		t.Fatalf("write SetupConnection: %v", err)
	}
	mt, resp, err := nc.ReadSV2Frame()
	if err != nil || mt != SV2MsgSetupConnectionSuccess || len(resp) != 6 {
		t.Fatalf("SetupConnectionSuccess failed: mt=%d len=%d err=%v", mt, len(resp), err)
	}

	user := "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4.SV2Rig"
	var openPld []byte
	var reqID [4]byte
	binary.LittleEndian.PutUint32(reqID[:], 7)
	openPld = append(openPld, reqID[:]...)
	openPld = append(openPld, byte(len(user)))
	openPld = append(openPld, []byte(user)...)
	if err := nc.WriteSV2Frame(SV2MsgOpenStandardMiningChannel, openPld); err != nil {
		t.Fatalf("write OpenStandardMiningChannel: %v", err)
	}
	mt, openOk, err := nc.ReadSV2Frame()
	if err != nil || mt != SV2MsgOpenStandardMiningChannelOk {
		t.Fatalf("OpenStandardMiningChannelOk failed: mt=%d err=%v", mt, err)
	}
	channelID := binary.LittleEndian.Uint32(openOk[4:8])

	mt, jobPld, err := nc.ReadSV2Frame()
	if err != nil || mt != SV2MsgNewMiningJob || len(jobPld) < 45 {
		t.Fatalf("NewMiningJob failed: mt=%d len=%d err=%v", mt, len(jobPld), err)
	}
	jobID := binary.LittleEndian.Uint32(jobPld[4:8])
	version := binary.LittleEndian.Uint32(jobPld[9:13])
	var merkleRoot [32]byte
	copy(merkleRoot[:], jobPld[13:45])

	mt, prevPld, err := nc.ReadSV2Frame()
	if err != nil || mt != SV2MsgSetNewPrevHash || len(prevPld) < 48 {
		t.Fatalf("SetNewPrevHash failed: mt=%d len=%d err=%v", mt, len(prevPld), err)
	}
	var prevHash [32]byte
	copy(prevHash[:], prevPld[8:40])
	ntime := binary.LittleEndian.Uint32(prevPld[40:44])
	nbits := binary.LittleEndian.Uint32(prevPld[44:48])

	target := bitcoin.DifficultyToTarget(spec.StartDiff)
	var winningNonce uint32
	found := false
	for nonce := uint32(0); nonce < 100000; nonce++ {
		hdr := bitcoin.BuildBlockHeader(version, prevHash, merkleRoot, ntime, nbits, nonce)
		h := bitcoin.DoubleSHA256(hdr[:])
		if bitcoin.HashToBig(h).Cmp(target) <= 0 {
			winningNonce = nonce
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("failed to find low-diff share within 100k nonces")
	}

	var sub [24]byte
	binary.LittleEndian.PutUint32(sub[0:4], channelID)
	binary.LittleEndian.PutUint32(sub[4:8], 1)
	binary.LittleEndian.PutUint32(sub[8:12], jobID)
	binary.LittleEndian.PutUint32(sub[12:16], winningNonce)
	binary.LittleEndian.PutUint32(sub[16:20], ntime)
	binary.LittleEndian.PutUint32(sub[20:24], version)
	if err := nc.WriteSV2Frame(SV2MsgSubmitSharesStandard, sub[:]); err != nil {
		t.Fatalf("write SubmitSharesStandard: %v", err)
	}
	mt, subOk, err := nc.ReadSV2Frame()
	if err != nil || mt != SV2MsgSubmitSharesSuccess || len(subOk) != 20 {
		t.Fatalf("SubmitSharesSuccess failed: mt=%d len=%d err=%v", mt, len(subOk), err)
	}
}
