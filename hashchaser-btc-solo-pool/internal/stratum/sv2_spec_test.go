package stratum

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"net"
	"testing"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/config"
	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/storage"
)

func newTestSV2Engine(t *testing.T) (*PoolEngine, *bitcoin.BlockTemplate, func()) {
	t.Helper()
	dir := t.TempDir()
	db, err := storage.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{Network: "regtest"}
	eng, err := NewPoolEngine(cfg, db, nil)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	tpl := &bitcoin.BlockTemplate{
		Version:           0x20000000,
		PreviousBlockHash: "0000000000000000000000000000000000000000000000000000000000000001",
		CoinbaseValue:     312500000,
		Bits:              "1d00ffff",
		Height:            900100,
		CurTime:           1766708000,
	}
	eng.mu.Lock()
	eng.template = tpl
	eng.mu.Unlock()
	return eng, tpl, func() { db.Close() }
}

// TestSV2SpecPinnedStandardChannel verifies exact official SV2 message IDs (0x00, 0x01, 0x10, 0x11, 0x15, 0x20, 0x1a, 0x1c, 0x1d),
// extension_type channel_msg bit (0x8000 vs 0x0000), OPTION[U32] ntime_start (45B future vs 49B active),
// version rolling acceptance, and SubmitSharesError replies.
func TestSV2SpecPinnedStandardChannel(t *testing.T) {
	eng, tpl, cleanup := newTestSV2Engine(t)
	defer cleanup()

	authXOnly, err := DecodeSV2AuthorityPubKey(eng.SV2AuthorityPublicKey())
	if err != nil {
		t.Fatal(err)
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
		t.Fatalf("Noise NX handshake: %v", err)
	}

	// SetupConnection (0x00) -> SetupConnectionSuccess (0x01, ext=0x0000)
	var setupPld [12]byte
	binary.LittleEndian.PutUint16(setupPld[1:3], 2)
	binary.LittleEndian.PutUint16(setupPld[3:5], 2)
	if err := nc.WriteSV2Frame(0x00, setupPld[:]); err != nil {
		t.Fatal(err)
	}
	ext, mt, resp, err := nc.ReadSV2FrameWithExt()
	if err != nil || ext != 0x0000 || mt != 0x01 || len(resp) != 6 {
		t.Fatalf("SetupConnectionSuccess: ext=0x%04x mt=0x%02x len=%d err=%v", ext, mt, len(resp), err)
	}

	// OpenStandardMiningChannel (0x10) with nominal_hash_rate + max_target (all 0xFF)
	user := "bc1pl45d55p3jpfmqtynj5ksmmw5j6ma9pvd290c9sefvh4paydncxdq623fme.Alnitak"
	var openPld []byte
	var u4 [4]byte
	binary.LittleEndian.PutUint32(u4[:], 11)
	openPld = append(openPld, u4[:]...)
	openPld = append(openPld, byte(len(user)))
	openPld = append(openPld, []byte(user)...)
	binary.LittleEndian.PutUint32(u4[:], math.Float32bits(0)) // let pool use spec.StartDiff
	openPld = append(openPld, u4[:]...)
	openPld = append(openPld, bytes.Repeat([]byte{0xff}, 32)...)

	if err := nc.WriteSV2Frame(0x10, openPld); err != nil {
		t.Fatal(err)
	}
	ext, mt, openOk, err := nc.ReadSV2FrameWithExt()
	if err != nil || ext != 0x0000 || mt != 0x11 || len(openOk) != 49 {
		t.Fatalf("OpenStandardMiningChannelSuccess: ext=0x%04x mt=0x%02x len=%d err=%v", ext, mt, len(openOk), err)
	}
	channelID := binary.LittleEndian.Uint32(openOk[4:8])

	// First job MUST be future NewMiningJob (0x15, ext=0x8000, len=45, option_flag=0x00)
	ext, mt, jobPld, err := nc.ReadSV2FrameWithExt()
	if err != nil || ext != 0x8000 || mt != 0x15 || len(jobPld) != 45 {
		t.Fatalf("future NewMiningJob: ext=0x%04x mt=0x%02x len=%d err=%v", ext, mt, len(jobPld), err)
	}
	if jobPld[8] != 0x00 {
		t.Fatalf("future NewMiningJob ntime_start OPTION flag must be 0x00, got 0x%02x", jobPld[8])
	}
	jobID := binary.LittleEndian.Uint32(jobPld[4:8])
	baseVersion := binary.LittleEndian.Uint32(jobPld[9:13])
	var merkleRoot [32]byte
	copy(merkleRoot[:], jobPld[13:45])

	// Followed immediately by SetNewPrevHash (0x20, ext=0x8000, len=48)
	ext, mt, prevPld, err := nc.ReadSV2FrameWithExt()
	if err != nil || ext != 0x8000 || mt != 0x20 || len(prevPld) != 48 {
		t.Fatalf("SetNewPrevHash: ext=0x%04x mt=0x%02x len=%d err=%v", ext, mt, len(prevPld), err)
	}
	var prevHash [32]byte
	copy(prevHash[:], prevPld[8:40])
	ntime := binary.LittleEndian.Uint32(prevPld[40:44])
	nbits := binary.LittleEndian.Uint32(prevPld[44:48])

	// Mine a valid share WITH BIP320 version rolling bit set
	rolledVersion := baseVersion | 0x00004000
	target := bitcoin.DifficultyToTarget(spec.StartDiff)
	var winningNonce uint32
	found := false
	for nonce := uint32(0); nonce < 200000; nonce++ {
		hdr := bitcoin.BuildBlockHeader(rolledVersion, prevHash, merkleRoot, ntime, nbits, nonce)
		h := bitcoin.DoubleSHA256(hdr[:])
		if bitcoin.HashToBig(h).Cmp(target) <= 0 {
			winningNonce = nonce
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("failed to mine low-diff share")
	}

	// SubmitSharesStandard (0x1a) -> SubmitSharesSuccess (0x1c, ext=0x8000)
	var sub [24]byte
	binary.LittleEndian.PutUint32(sub[0:4], channelID)
	binary.LittleEndian.PutUint32(sub[4:8], 1)
	binary.LittleEndian.PutUint32(sub[8:12], jobID)
	binary.LittleEndian.PutUint32(sub[12:16], winningNonce)
	binary.LittleEndian.PutUint32(sub[16:20], ntime)
	binary.LittleEndian.PutUint32(sub[20:24], rolledVersion)
	if err := nc.WriteSV2Frame(0x1a, sub[:]); err != nil {
		t.Fatal(err)
	}
	ext, mt, subOk, err := nc.ReadSV2FrameWithExt()
	if err != nil || ext != 0x8000 || mt != 0x1c || len(subOk) != 20 {
		t.Fatalf("SubmitSharesSuccess: ext=0x%04x mt=0x%02x len=%d err=%v", ext, mt, len(subOk), err)
	}

	// Resubmit same share -> SubmitSharesError (0x1d, ext=0x8000, "duplicate-share")
	binary.LittleEndian.PutUint32(sub[4:8], 2)
	if err := nc.WriteSV2Frame(0x1a, sub[:]); err != nil {
		t.Fatal(err)
	}
	ext, mt, subErr, err := nc.ReadSV2FrameWithExt()
	if err != nil || ext != 0x8000 || mt != 0x1d {
		t.Fatalf("expected SubmitSharesError 0x1d for duplicate, got ext=0x%04x mt=0x%02x err=%v", ext, mt, err)
	}
	errCode, _, _ := readStr0255(subErr, 8)
	if errCode != "duplicate-share" {
		t.Fatalf("expected duplicate-share error, got %q", errCode)
	}

	// Mid-block non-clean NewMiningJob MUST be 49 bytes with option_flag=0x01 + 4-byte LE ntime
	eng.mu.RLock()
	var sess *sv2Session
	for _, s := range eng.sv2Sess {
		sess = s
	}
	eng.mu.RUnlock()
	go sess.pushJob(tpl, false)
	ext, mt, activeJob, err := nc.ReadSV2FrameWithExt()
	if err != nil || ext != 0x8000 || mt != 0x15 || len(activeJob) != 49 {
		t.Fatalf("active NewMiningJob: ext=0x%04x mt=0x%02x len=%d err=%v", ext, mt, len(activeJob), err)
	}
	if activeJob[8] != 0x01 || binary.LittleEndian.Uint32(activeJob[9:13]) != tpl.CurTime {
		t.Fatalf("active NewMiningJob bad ntime_start option: flag=0x%02x ntime=%d", activeJob[8], binary.LittleEndian.Uint32(activeJob[9:13]))
	}
}

// TestSV2SpecPinnedExtendedChannel verifies full encrypted Noise NX Extended Channel flow:
// OpenExtendedMiningChannel (0x13) -> OpenExtendedMiningChannelSuccess (0x14) ->
// NewExtendedMiningJob (0x1f) + SetNewPrevHash (0x20) -> SubmitSharesExtended (0x1b) -> SubmitSharesSuccess (0x1c).
func TestSV2SpecPinnedExtendedChannel(t *testing.T) {
	eng, _, cleanup := newTestSV2Engine(t)
	defer cleanup()

	authXOnly, err := DecodeSV2AuthorityPubKey(eng.SV2AuthorityPublicKey())
	if err != nil {
		t.Fatal(err)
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
		t.Fatalf("Noise NX handshake: %v", err)
	}

	// SetupConnection (0x00)
	var setupPld [12]byte
	binary.LittleEndian.PutUint16(setupPld[1:3], 2)
	binary.LittleEndian.PutUint16(setupPld[3:5], 2)
	if err := nc.WriteSV2Frame(0x00, setupPld[:]); err != nil {
		t.Fatal(err)
	}
	if _, mt, _, err := nc.ReadSV2FrameWithExt(); err != nil || mt != 0x01 {
		t.Fatalf("SetupConnectionSuccess failed: mt=0x%02x err=%v", mt, err)
	}

	// OpenExtendedMiningChannel (0x13): request_id(4) + user(STR0_255) + nominal_hr(4) + max_target(32) + min_extranonce_size(2)
	user := "bc1qe5262654ec84e9fsxagja8r2nsq75f9f4hqrrz.Alnilam"
	var openPld []byte
	var u4 [4]byte
	var u2 [2]byte
	binary.LittleEndian.PutUint32(u4[:], 22)
	openPld = append(openPld, u4[:]...)
	openPld = append(openPld, byte(len(user)))
	openPld = append(openPld, []byte(user)...)
	binary.LittleEndian.PutUint32(u4[:], math.Float32bits(0))
	openPld = append(openPld, u4[:]...)
	openPld = append(openPld, bytes.Repeat([]byte{0xff}, 32)...)
	binary.LittleEndian.PutUint16(u2[:], 2) // ForgeOS SV2_MIN_EXTRANONCE_SIZE = 2
	openPld = append(openPld, u2[:]...)

	if err := nc.WriteSV2Frame(0x13, openPld); err != nil {
		t.Fatal(err)
	}
	ext, mt, openOk, err := nc.ReadSV2FrameWithExt()
	if err != nil || ext != 0x0000 || mt != 0x14 {
		t.Fatalf("OpenExtendedMiningChannelSuccess: ext=0x%04x mt=0x%02x err=%v", ext, mt, err)
	}
	// Verify ForgeOS exact length rule: 4 + 4 + 32 + 2 + 1 + prefix_len + 4 == len(openOk)
	channelID := binary.LittleEndian.Uint32(openOk[4:8])
	extranonceSize := binary.LittleEndian.Uint16(openOk[40:42])
	prefixLen := int(openOk[42])
	if 43+prefixLen+4 != len(openOk) || extranonceSize != 4 || prefixLen != 4 {
		t.Fatalf("OpenExtendedMiningChannelSuccess bad layout: len=%d enSize=%d prefixLen=%d", len(openOk), extranonceSize, prefixLen)
	}
	enPrefix := make([]byte, prefixLen)
	copy(enPrefix, openOk[43:43+prefixLen])

	// Receive future NewExtendedMiningJob (0x1f, ext=0x8000)
	ext, mt, extJob, err := nc.ReadSV2FrameWithExt()
	if err != nil || ext != 0x8000 || mt != 0x1f {
		t.Fatalf("NewExtendedMiningJob: ext=0x%04x mt=0x%02x err=%v", ext, mt, err)
	}
	pos := 0
	jobCh := binary.LittleEndian.Uint32(extJob[pos : pos+4])
	pos += 4
	jobID := binary.LittleEndian.Uint32(extJob[pos : pos+4])
	pos += 4
	if jobCh != channelID || extJob[pos] != 0x00 {
		t.Fatalf("NewExtendedMiningJob bad channel or option_flag: ch=%d flag=0x%02x", jobCh, extJob[pos])
	}
	pos++
	baseVersion := binary.LittleEndian.Uint32(extJob[pos : pos+4])
	pos += 4
	if extJob[pos] != 0x01 {
		t.Fatalf("expected version_rolling_allowed=1, got %d", extJob[pos])
	}
	pos++
	merkleCount := int(extJob[pos])
	pos++
	branches := make([][32]byte, merkleCount)
	for i := 0; i < merkleCount; i++ {
		copy(branches[i][:], extJob[pos:pos+32])
		pos += 32
	}
	cbPreLen := int(binary.LittleEndian.Uint16(extJob[pos : pos+2]))
	pos += 2
	cbPre := extJob[pos : pos+cbPreLen]
	pos += cbPreLen
	cbSufLen := int(binary.LittleEndian.Uint16(extJob[pos : pos+2]))
	pos += 2
	cbSuf := extJob[pos : pos+cbSufLen]
	if cbPreLen == 0 || cbSufLen == 0 {
		t.Fatalf("empty coinbase prefix/suffix in NewExtendedMiningJob")
	}

	// Receive SetNewPrevHash (0x20, ext=0x8000)
	ext, mt, prevPld, err := nc.ReadSV2FrameWithExt()
	if err != nil || ext != 0x8000 || mt != 0x20 || len(prevPld) != 48 {
		t.Fatalf("SetNewPrevHash: ext=0x%04x mt=0x%02x len=%d err=%v", ext, mt, len(prevPld), err)
	}
	var prevHash [32]byte
	copy(prevHash[:], prevPld[8:40])
	ntime := binary.LittleEndian.Uint32(prevPld[40:44])
	nbits := binary.LittleEndian.Uint32(prevPld[44:48])

	// Miner picks its own non-zero 4-byte extranonce, builds coinbase & merkle root, and mines a share with version rolling
	customEN2 := []byte{0xde, 0xad, 0xbe, 0xef}
	cbFull := bitcoin.AssembleCoinbaseNonWitness(cbPre, enPrefix, customEN2, cbSuf)
	cbTxid := bitcoin.DoubleSHA256(cbFull)
	merkleRoot := bitcoin.ComputeMerkleRoot(cbTxid, branches)

	rolledVersion := baseVersion | 0x00008000
	target := bitcoin.DifficultyToTarget(spec.StartDiff)
	var winningNonce uint32
	found := false
	for nonce := uint32(0); nonce < 200000; nonce++ {
		hdr := bitcoin.BuildBlockHeader(rolledVersion, prevHash, merkleRoot, ntime, nbits, nonce)
		h := bitcoin.DoubleSHA256(hdr[:])
		if bitcoin.HashToBig(h).Cmp(target) <= 0 {
			winningNonce = nonce
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("failed to mine extended low-diff share")
	}

	// SubmitSharesExtended (0x1b): 24-byte standard fields + B0_32(extranonce)
	var sub []byte
	var hdr24 [24]byte
	binary.LittleEndian.PutUint32(hdr24[0:4], channelID)
	binary.LittleEndian.PutUint32(hdr24[4:8], 1)
	binary.LittleEndian.PutUint32(hdr24[8:12], jobID)
	binary.LittleEndian.PutUint32(hdr24[12:16], winningNonce)
	binary.LittleEndian.PutUint32(hdr24[16:20], ntime)
	binary.LittleEndian.PutUint32(hdr24[20:24], rolledVersion)
	sub = append(sub, hdr24[:]...)
	sub = append(sub, byte(len(customEN2)))
	sub = append(sub, customEN2...)

	if err := nc.WriteSV2Frame(0x1b, sub); err != nil {
		t.Fatal(err)
	}
	ext, mt, subOk, err := nc.ReadSV2FrameWithExt()
	if err != nil || ext != 0x8000 || mt != 0x1c || len(subOk) != 20 {
		t.Fatalf("SubmitSharesSuccess for Extended: ext=0x%04x mt=0x%02x len=%d err=%v", ext, mt, len(subOk), err)
	}

	// Verify pool recorded the accepted share and best share
	miners := eng.ActiveMiners("SV2")
	if len(miners) != 1 || miners[0].Worker != "Alnilam" || miners[0].Accepted != 1 || miners[0].BestShare <= 0 {
		t.Fatalf("unexpected SV2 extended miner snapshot: %+v", miners)
	}
}

func TestSV2PlaintextWriteFrameNoRecursionAndIdleSetTarget(t *testing.T) {
	eng, _, cleanup := newTestSV2Engine(t)
	defer cleanup()

	cliNet, srvNet := net.Pipe()
	defer cliNet.Close()
	defer srvNet.Close()

	spec := PortSpec{Name: "SV2", Port: 4336, Protocol: "SV2", StartDiff: 512, MinDiff: 1, MaxDiff: 1e12}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go eng.handleSV2Conn(ctx, srvNet, spec)

	// Send plaintext SetupConnection (0x00) — verifies writeFrame calls writeSV2Frame instead of recursing!
	var setupPld [12]byte
	binary.LittleEndian.PutUint16(setupPld[1:3], 2)
	binary.LittleEndian.PutUint16(setupPld[3:5], 2)
	if err := writeSV2Frame(cliNet, 0x00, setupPld[:]); err != nil {
		t.Fatal(err)
	}
	mt, resp, err := readSV2Frame(cliNet)
	if err != nil || mt != 0x01 || len(resp) != 6 {
		t.Fatalf("plaintext SetupConnectionSuccess failed: mt=0x%02x len=%d err=%v", mt, len(resp), err)
	}

	// Authorize and verify SV2 idle VarDiff step-down sends SetTarget (0x21, 36 bytes)
	eng.mu.RLock()
	var sess *sv2Session
	for _, s := range eng.sv2Sess {
		sess = s
	}
	eng.mu.RUnlock()
	sess.mu.Lock()
	sess.authorized = true
	sess.connectedAt = time.Now().UTC().Add(-2 * time.Minute)
	sess.lastVarDiffAt = sess.connectedAt
	sess.mu.Unlock()

	go func() {
		sess.maybeIdleStepDown(time.Now().UTC())
	}()
	mt, tgtPld, err := readSV2Frame(cliNet)
	if err != nil || mt != 0x21 || len(tgtPld) != 36 {
		t.Fatalf("expected SetTarget 0x21 (36B), got mt=0x%02x len=%d err=%v", mt, len(tgtPld), err)
	}
	if sess.currentDiff != 256 {
		t.Fatalf("expected SV2 idle step-down 512 -> 256, got %.1f", sess.currentDiff)
	}
}
