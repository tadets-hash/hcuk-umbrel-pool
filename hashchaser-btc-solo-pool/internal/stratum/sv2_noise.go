package stratum

import (
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/big"
	"sync"
	"time"

	"github.com/btcsuite/btcd/btcec/v2"
	"github.com/btcsuite/btcd/btcec/v2/schnorr"
	"golang.org/x/crypto/chacha20poly1305"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
)

// Official Stratum V2 Noise NX protocol constants (SV2 Spec 04-Protocol-Security / SRI noise_sv2).
const (
	SV2NoiseProtocolName        = "Noise_NX_Secp256k1+EllSwift_ChaChaPoly_SHA256"
	SV2NoiseMaxPlaintextChunk   = 65519 // 65535 - 16 (Poly1305 MAC tag)
	SV2NoiseHeaderPlaintextLen  = 6
	SV2NoiseHeaderCiphertextLen = 6 + chacha20poly1305.Overhead // 22 bytes
	SV2NoiseAct1Len             = 64                            // 64-byte EllSwift ephemeral pubkey
	SV2NoiseAct2Len             = 64 + 80 + 90                  // 234 bytes: ell_e || enc(ell_s) || enc(cert)
	SV2SignatureNoiseMsgLen     = 2 + 4 + 4 + 64                // 74 bytes
)

var (
	// secp256k1 field prime p = 2^256 - 2^32 - 977
	secpP, _ = new(big.Int).SetString("fffffffffffffffffffffffffffffffffffffffffffffffffffffffefffffc2f", 16)
	// BIP324 ElligatorSwift constant c = sqrt(-3) mod p (the square one)
	ellSwiftC, _ = new(big.Int).SetString("0a2d2ba93507f1df233770c2a797962cc61f6d15da14ecd47d8d27ae1cd5f852", 16)
	// (p + 1) / 4 for modular square roots since p == 3 (mod 4)
	secpSqrtExp = new(big.Int).Rsh(new(big.Int).Add(secpP, big.NewInt(1)), 2)

	bigZero  = big.NewInt(0)
	bigOne   = big.NewInt(1)
	bigTwo   = big.NewInt(2)
	bigThree = big.NewInt(3)
	bigFour  = big.NewInt(4)
	bigSeven = big.NewInt(7)
	inv2ModP = new(big.Int).ModInverse(bigTwo, secpP)
	cMinus1  = new(big.Int).Mod(new(big.Int).Sub(bigOne, ellSwiftC), secpP) // 1 - c mod p
	cPlus1   = new(big.Int).Mod(new(big.Int).Add(bigOne, ellSwiftC), secpP) // 1 + c mod p

	// SHA256("Noise_NX_Secp256k1+EllSwift_ChaChaPoly_SHA256")
	sv2NoiseHashedProtocolName = sha256.Sum256([]byte(SV2NoiseProtocolName))
	// BIP340 tagged hash prefix for "bip324_ellswift_xonly_ecdh"
	bip324ECDHNameHash = sha256.Sum256([]byte("bip324_ellswift_xonly_ecdh"))
)

// --- BIP324 ElligatorSwift on secp256k1 ---

func modP(x *big.Int) *big.Int {
	r := new(big.Int).Mod(x, secpP)
	if r.Sign() < 0 {
		r.Add(r, secpP)
	}
	return r
}

func modAdd(a, b *big.Int) *big.Int { return modP(new(big.Int).Add(a, b)) }
func modSub(a, b *big.Int) *big.Int { return modP(new(big.Int).Sub(a, b)) }
func modMul(a, b *big.Int) *big.Int { return modP(new(big.Int).Mul(a, b)) }
func modNeg(a *big.Int) *big.Int    { return modP(new(big.Int).Neg(a)) }

func modInv(a *big.Int) *big.Int {
	return new(big.Int).ModInverse(modP(a), secpP)
}

func modSqrt(a *big.Int) (*big.Int, bool) {
	a = modP(a)
	if a.Sign() == 0 {
		return new(big.Int), true
	}
	r := new(big.Int).Exp(a, secpSqrtExp, secpP)
	if modMul(r, r).Cmp(a) != 0 {
		return nil, false
	}
	return r, true
}

// liftX returns the even-Y coordinate for x on y^2 = x^3 + 7 (mod p), or false if not on curve.
func liftX(x *big.Int) (*big.Int, bool) {
	x = modP(x)
	rhs := modAdd(modMul(modMul(x, x), x), bigSeven)
	y, ok := modSqrt(rhs)
	if !ok {
		return nil, false
	}
	if y.Bit(0) == 1 {
		y = modSub(secpP, y)
	}
	return y, true
}

// xSwiftEC implements BIP324 XSwiftEC(u, t) -> valid curve X coordinate.
func xSwiftEC(uIn, tIn *big.Int) *big.Int {
	u := modP(uIn)
	t := modP(tIn)
	if u.Sign() == 0 {
		u = new(big.Int).Set(bigOne)
	}
	if t.Sign() == 0 {
		t = new(big.Int).Set(bigOne)
	}
	u3 := modMul(modMul(u, u), u)
	t2 := modMul(t, t)
	if modAdd(modAdd(u3, t2), bigSeven).Sign() == 0 {
		t = modMul(bigTwo, t)
		t2 = modMul(t, t)
	}
	// X = (u^3 + 7 - t^2) / (2t) mod p
	numX := modSub(modAdd(u3, bigSeven), t2)
	denX := modMul(bigTwo, t)
	X := modMul(numX, modInv(denX))
	// Y = (X + t) / (c * u) mod p
	Y := modMul(modAdd(X, t), modInv(modMul(ellSwiftC, u)))

	// Try {u + 4*Y^2, (-X/Y - u)/2, (X/Y - u)/2} in order
	x1 := modAdd(u, modMul(bigFour, modMul(Y, Y)))
	if _, ok := liftX(x1); ok {
		return x1
	}
	xOverY := modMul(X, modInv(Y))
	x2 := modMul(modSub(modNeg(xOverY), u), inv2ModP)
	if _, ok := liftX(x2); ok {
		return x2
	}
	x3 := modMul(modSub(xOverY, u), inv2ModP)
	return x3
}

// xSwiftECInv implements BIP324 XSwiftECInv(x, u, case) -> t or nil.
func xSwiftECInv(xIn, uIn *big.Int, c uint8) *big.Int {
	x := modP(xIn)
	u := modP(uIn)
	var v, s *big.Int
	if (c & 2) == 0 {
		if _, ok := liftX(modNeg(modAdd(x, u))); ok {
			return nil
		}
		v = x
		u3Plus7 := modAdd(modMul(modMul(u, u), u), bigSeven)
		denom := modAdd(modAdd(modMul(u, u), modMul(u, v)), modMul(v, v))
		if denom.Sign() == 0 {
			return nil
		}
		s = modMul(modNeg(u3Plus7), modInv(denom))
	} else {
		s = modSub(x, u)
		if s.Sign() == 0 {
			return nil
		}
		u2 := modMul(u, u)
		u3Plus7 := modAdd(modMul(u2, u), bigSeven)
		// -s * (4*(u^3 + 7) + 3*u^2*s)
		inner := modAdd(modMul(bigFour, u3Plus7), modMul(modMul(bigThree, u2), s))
		r, ok := modSqrt(modMul(modNeg(s), inner))
		if !ok {
			return nil
		}
		if (c&1) == 1 && r.Sign() == 0 {
			return nil
		}
		v = modMul(modSub(modMul(r, modInv(s)), u), inv2ModP)
	}
	w, ok := modSqrt(s)
	if !ok {
		return nil
	}
	var factor *big.Int
	switch c & 5 {
	case 0:
		factor = modNeg(modAdd(modMul(modMul(u, cMinus1), inv2ModP), v))
	case 1:
		factor = modAdd(modMul(modMul(u, cPlus1), inv2ModP), v)
	case 4:
		factor = modAdd(modMul(modMul(u, cMinus1), inv2ModP), v)
	case 5:
		factor = modNeg(modAdd(modMul(modMul(u, cPlus1), inv2ModP), v))
	}
	return modMul(w, factor)
}

// EllSwiftEncode creates a random 64-byte BIP324 ElligatorSwift encoding of priv's public key X coordinate.
func EllSwiftEncode(priv *btcec.PrivateKey) ([64]byte, error) {
	var out [64]byte
	pubX := new(big.Int).SetBytes(schnorr.SerializePubKey(priv.PubKey()))
	var buf [33]byte
	for {
		if _, err := rand.Read(buf[:]); err != nil {
			return out, err
		}
		u := modP(new(big.Int).SetBytes(buf[:32]))
		if u.Sign() == 0 {
			continue
		}
		t := xSwiftECInv(pubX, u, buf[32]&7)
		if t == nil {
			continue
		}
		u.FillBytes(out[:32])
		t.FillBytes(out[32:64])
		return out, nil
	}
}

// EllSwiftDecodeX decodes a 64-byte ElligatorSwift pubkey to its 32-byte x-only coordinate.
func EllSwiftDecodeX(ell [64]byte) [32]byte {
	u := new(big.Int).SetBytes(ell[:32])
	t := new(big.Int).SetBytes(ell[32:64])
	x := xSwiftEC(u, t)
	var out [32]byte
	x.FillBytes(out[:])
	return out
}

// EllSwiftECDH computes BIP324 ellswift_xdh:
// TaggedHash("bip324_ellswift_xonly_ecdh", ellA || ellB || x32)
// where ellA is the Initiator's 64-byte EllSwift pubkey and ellB is the Responder's.
func EllSwiftECDH(ellA, ellB [64]byte, priv *btcec.PrivateKey, isResponder bool) ([32]byte, error) {
	var out [32]byte
	theirs := ellB
	if isResponder {
		theirs = ellA
	}
	xTheirs := xSwiftEC(new(big.Int).SetBytes(theirs[:32]), new(big.Int).SetBytes(theirs[32:64]))
	yTheirs, ok := liftX(xTheirs)
	if !ok {
		return out, errors.New("sv2 ellswift: invalid decoded point")
	}
	sharedX, _ := btcec.S256().ScalarMult(xTheirs, yTheirs, priv.Serialize())
	if sharedX == nil || sharedX.Sign() == 0 {
		return out, errors.New("sv2 ellswift: point at infinity")
	}
	var x32 [32]byte
	sharedX.FillBytes(x32[:])

	h := sha256.New()
	h.Write(bip324ECDHNameHash[:])
	h.Write(bip324ECDHNameHash[:])
	h.Write(ellA[:])
	h.Write(ellB[:])
	h.Write(x32[:])
	copy(out[:], h.Sum(nil))
	return out, nil
}

// --- SV2 Spec 4.7 Authority Public Key Base58Check Encoding ---

const base58Alphabet = "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"

func base58Encode(input []byte) string {
	x := new(big.Int).SetBytes(input)
	base := big.NewInt(58)
	mod := new(big.Int)
	var out []byte
	for x.Sign() > 0 {
		x.DivMod(x, base, mod)
		out = append(out, base58Alphabet[mod.Int64()])
	}
	for _, b := range input {
		if b == 0 {
			out = append(out, base58Alphabet[0])
		} else {
			break
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return string(out)
}

func base58Decode(s string) ([]byte, error) {
	x := new(big.Int)
	base := big.NewInt(58)
	for i := 0; i < len(s); i++ {
		idx := -1
		for j := 0; j < len(base58Alphabet); j++ {
			if base58Alphabet[j] == s[i] {
				idx = j
				break
			}
		}
		if idx < 0 {
			return nil, fmt.Errorf("invalid base58 char %q", s[i])
		}
		x.Mul(x, base)
		x.Add(x, big.NewInt(int64(idx)))
	}
	raw := x.Bytes()
	leadingZeros := 0
	for i := 0; i < len(s) && s[i] == base58Alphabet[0]; i++ {
		leadingZeros++
	}
	out := make([]byte, leadingZeros+len(raw))
	copy(out[leadingZeros:], raw)
	return out, nil
}

// EncodeSV2AuthorityPubKey encodes a 32-byte x-only secp256k1 pubkey in SRI Base58Check format:
// version [0x01, 0x00] || xOnly[0:32] || DoubleSHA256(version||xOnly)[0:4].
func EncodeSV2AuthorityPubKey(xOnly [32]byte) string {
	var raw [38]byte
	raw[0] = 0x01
	raw[1] = 0x00
	copy(raw[2:34], xOnly[:])
	chk := bitcoin.DoubleSHA256(raw[:34])
	copy(raw[34:38], chk[:4])
	return base58Encode(raw[:])
}

// DecodeSV2AuthorityPubKey decodes an SRI Base58Check Authority Public Key into its 32-byte x-only pubkey.
func DecodeSV2AuthorityPubKey(encoded string) ([32]byte, error) {
	var out [32]byte
	raw, err := base58Decode(encoded)
	if err != nil {
		return out, err
	}
	if len(raw) != 38 {
		return out, fmt.Errorf("invalid sv2 authority pubkey length: got %d, want 38", len(raw))
	}
	if raw[0] != 0x01 || raw[1] != 0x00 {
		return out, fmt.Errorf("unsupported sv2 authority pubkey version: [%d,%d]", raw[0], raw[1])
	}
	chk := bitcoin.DoubleSHA256(raw[:34])
	for i := 0; i < 4; i++ {
		if raw[34+i] != chk[i] {
			return out, errors.New("invalid sv2 authority pubkey checksum")
		}
	}
	copy(out[:], raw[2:34])
	return out, nil
}

// --- SV2 Spec 4.5.2.1 SIGNATURE_NOISE_MESSAGE (BIP340 Schnorr Certificate) ---

// BuildSV2SignatureNoiseMessage signs staticXOnly using authorityPriv and returns the 74-byte SIGNATURE_NOISE_MESSAGE.
func BuildSV2SignatureNoiseMessage(authorityPriv *btcec.PrivateKey, staticXOnly [32]byte, validFrom, notValidAfter uint32) ([SV2SignatureNoiseMsgLen]byte, error) {
	var out [SV2SignatureNoiseMsgLen]byte
	// version = 0 (u16 LE), valid_from (u32 LE), not_valid_after (u32 LE)
	binary.LittleEndian.PutUint16(out[0:2], 0)
	binary.LittleEndian.PutUint32(out[2:6], validFrom)
	binary.LittleEndian.PutUint32(out[6:10], notValidAfter)

	var preimage [42]byte
	copy(preimage[0:10], out[0:10])
	copy(preimage[10:42], staticXOnly[:])
	digest := sha256.Sum256(preimage[:])

	sig, err := schnorr.Sign(authorityPriv, digest[:])
	if err != nil {
		return out, err
	}
	copy(out[10:74], sig.Serialize())
	return out, nil
}

// VerifySV2SignatureNoiseMessage verifies a 74-byte SIGNATURE_NOISE_MESSAGE against authorityXOnly and staticXOnly.
func VerifySV2SignatureNoiseMessage(cert []byte, staticXOnly, authorityXOnly [32]byte, now uint32) error {
	if len(cert) != SV2SignatureNoiseMsgLen {
		return fmt.Errorf("invalid cert len: %d", len(cert))
	}
	version := binary.LittleEndian.Uint16(cert[0:2])
	if version != 0 {
		return fmt.Errorf("unsupported cert version: %d", version)
	}
	validFrom := binary.LittleEndian.Uint32(cert[2:6])
	notValidAfter := binary.LittleEndian.Uint32(cert[6:10])
	if now < validFrom || now > notValidAfter {
		return fmt.Errorf("cert expired or not yet valid (now=%d, valid=%d..%d)", now, validFrom, notValidAfter)
	}
	pub, err := schnorr.ParsePubKey(authorityXOnly[:])
	if err != nil {
		return err
	}
	sig, err := schnorr.ParseSignature(cert[10:74])
	if err != nil {
		return err
	}
	var preimage [42]byte
	copy(preimage[0:10], cert[0:10])
	copy(preimage[10:42], staticXOnly[:])
	digest := sha256.Sum256(preimage[:])
	if !sig.Verify(digest[:], pub) {
		return errors.New("sv2 certificate schnorr signature verification failed")
	}
	return nil
}

// --- Noise NX Symmetric & Cipher State (Noise_NX_Secp256k1+EllSwift_ChaChaPoly_SHA256) ---

func noiseHKDF2(ck, ikm []byte) ([32]byte, [32]byte) {
	mac := hmac.New(sha256.New, ck)
	mac.Write(ikm)
	tempKey := mac.Sum(nil)

	m1 := hmac.New(sha256.New, tempKey)
	m1.Write([]byte{0x01})
	var out1 [32]byte
	copy(out1[:], m1.Sum(nil))

	m2 := hmac.New(sha256.New, tempKey)
	m2.Write(out1[:])
	m2.Write([]byte{0x02})
	var out2 [32]byte
	copy(out2[:], m2.Sum(nil))
	return out1, out2
}

type sv2CipherState struct {
	aead  cipher.AEAD
	nonce uint64
}

func newSV2CipherState(key [32]byte) (*sv2CipherState, error) {
	a, err := chacha20poly1305.New(key[:])
	if err != nil {
		return nil, err
	}
	return &sv2CipherState{aead: a, nonce: 0}, nil
}

func (c *sv2CipherState) nextNonce() [12]byte {
	var n [12]byte
	binary.LittleEndian.PutUint64(n[4:12], c.nonce)
	c.nonce++
	return n
}

func (c *sv2CipherState) encrypt(ad, plaintext []byte) []byte {
	n := c.nextNonce()
	return c.aead.Seal(nil, n[:], plaintext, ad)
}

func (c *sv2CipherState) decrypt(ad, ciphertext []byte) ([]byte, error) {
	n := c.nextNonce()
	return c.aead.Open(nil, n[:], ciphertext, ad)
}

type sv2HandshakeState struct {
	ck [32]byte
	h  [32]byte
	cs *sv2CipherState
}

func newSV2HandshakeState() *sv2HandshakeState {
	st := &sv2HandshakeState{ck: sv2NoiseHashedProtocolName}
	st.h = sha256.Sum256(st.ck[:])
	return st
}

func (st *sv2HandshakeState) mixHash(data []byte) {
	h := sha256.New()
	h.Write(st.h[:])
	h.Write(data)
	copy(st.h[:], h.Sum(nil))
}

func (st *sv2HandshakeState) mixKey(ikm []byte) error {
	var tempK [32]byte
	st.ck, tempK = noiseHKDF2(st.ck[:], ikm)
	cs, err := newSV2CipherState(tempK)
	if err != nil {
		return err
	}
	st.cs = cs
	return nil
}

func (st *sv2HandshakeState) encryptAndHash(plaintext []byte) []byte {
	if st.cs == nil {
		st.mixHash(plaintext)
		out := make([]byte, len(plaintext))
		copy(out, plaintext)
		return out
	}
	ct := st.cs.encrypt(st.h[:], plaintext)
	st.mixHash(ct)
	return ct
}

func (st *sv2HandshakeState) decryptAndHash(ciphertext []byte) ([]byte, error) {
	if st.cs == nil {
		st.mixHash(ciphertext)
		out := make([]byte, len(ciphertext))
		copy(out, ciphertext)
		return out, nil
	}
	pt, err := st.cs.decrypt(st.h[:], ciphertext)
	if err != nil {
		return nil, err
	}
	st.mixHash(ciphertext)
	return pt, nil
}

// sv2NoiseConn wraps an io.ReadWriter with Noise NX encrypted SV2 transport framing (Spec 4.6).
type sv2NoiseConn struct {
	rw    io.ReadWriter
	encMu sync.Mutex
	decMu sync.Mutex
	enc   *sv2CipherState
	dec   *sv2CipherState
}

// WriteSV2Frame encrypts and writes a single SV2 message (22-byte encrypted header + encrypted <=65519B chunks).
func (nc *sv2NoiseConn) WriteSV2Frame(msgType uint8, payload []byte) error {
	nc.encMu.Lock()
	defer nc.encMu.Unlock()

	var hdr [6]byte
	binary.LittleEndian.PutUint16(hdr[0:2], sv2FrameExtensionType(msgType))
	hdr[2] = msgType
	l := len(payload)
	hdr[3] = byte(l & 0xff)
	hdr[4] = byte((l >> 8) & 0xff)
	hdr[5] = byte((l >> 16) & 0xff)

	encHdr := nc.enc.encrypt(nil, hdr[:])
	if len(payload) <= SV2NoiseMaxPlaintextChunk {
		out := make([]byte, 0, len(encHdr)+len(payload)+chacha20poly1305.Overhead)
		out = append(out, encHdr...)
		if len(payload) > 0 {
			out = append(out, nc.enc.encrypt(nil, payload)...)
		}
		_, err := nc.rw.Write(out)
		return err
	}
	if _, err := nc.rw.Write(encHdr); err != nil {
		return err
	}
	for off := 0; off < len(payload); {
		end := off + SV2NoiseMaxPlaintextChunk
		if end > len(payload) {
			end = len(payload)
		}
		encChunk := nc.enc.encrypt(nil, payload[off:end])
		if _, err := nc.rw.Write(encChunk); err != nil {
			return err
		}
		off = end
	}
	return nil
}

// ReadSV2Frame reads and decrypts a single SV2 message.
func (nc *sv2NoiseConn) ReadSV2Frame() (uint8, []byte, error) {
	_, mt, pld, err := nc.ReadSV2FrameWithExt()
	return mt, pld, err
}

// ReadSV2FrameWithExt reads and decrypts a single SV2 message, also returning its 16-bit extension_type.
func (nc *sv2NoiseConn) ReadSV2FrameWithExt() (uint16, uint8, []byte, error) {
	nc.decMu.Lock()
	defer nc.decMu.Unlock()

	var encHdr [SV2NoiseHeaderCiphertextLen]byte
	if _, err := io.ReadFull(nc.rw, encHdr[:]); err != nil {
		return 0, 0, nil, err
	}
	hdr, err := nc.dec.decrypt(nil, encHdr[:])
	if err != nil {
		return 0, 0, nil, fmt.Errorf("sv2 noise header decrypt: %w", err)
	}
	if len(hdr) != 6 {
		return 0, 0, nil, errors.New("sv2 noise: bad decrypted header size")
	}
	extType := binary.LittleEndian.Uint16(hdr[0:2])
	msgType := hdr[2]
	pldLen := int(hdr[3]) | (int(hdr[4]) << 8) | (int(hdr[5]) << 16)
	if pldLen > 1<<20 {
		return 0, 0, nil, io.ErrShortBuffer
	}
	if pldLen == 0 {
		return extType, msgType, nil, nil
	}
	out := make([]byte, 0, pldLen)
	for len(out) < pldLen {
		rem := pldLen - len(out)
		chunkPlain := rem
		if chunkPlain > SV2NoiseMaxPlaintextChunk {
			chunkPlain = SV2NoiseMaxPlaintextChunk
		}
		encChunk := make([]byte, chunkPlain+chacha20poly1305.Overhead)
		if _, err := io.ReadFull(nc.rw, encChunk); err != nil {
			return 0, 0, nil, err
		}
		plain, err := nc.dec.decrypt(nil, encChunk)
		if err != nil {
			return 0, 0, nil, fmt.Errorf("sv2 noise payload decrypt: %w", err)
		}
		out = append(out, plain...)
	}
	return extType, msgType, out, nil
}

// SV2NoiseResponderHandshake executes the server side of SRI's Noise NX handshake.
// prefixBytes may hold initial bytes already read from rw for plaintext/Noise auto-detection.
func SV2NoiseResponderHandshake(rw io.ReadWriter, prefixBytes []byte, authorityPriv *btcec.PrivateKey) (*sv2NoiseConn, error) {
	if authorityPriv == nil {
		return nil, errors.New("sv2 noise: missing authority private key")
	}
	if len(prefixBytes) > SV2NoiseAct1Len {
		return nil, errors.New("sv2 noise: prefix longer than act 1")
	}

	// Act 1: read Initiator's 64-byte EllSwift ephemeral public key
	var ellRe [64]byte
	copy(ellRe[:], prefixBytes)
	if len(prefixBytes) < SV2NoiseAct1Len {
		if _, err := io.ReadFull(rw, ellRe[len(prefixBytes):]); err != nil {
			return nil, fmt.Errorf("sv2 noise act 1 read: %w", err)
		}
	}

	st := newSV2HandshakeState()
	st.mixHash(ellRe[:])
	if _, err := st.decryptAndHash(nil); err != nil {
		return nil, err
	}

	// Act 2: generate Responder ephemeral (e) and static (s) secp256k1 keypairs
	ePriv, err := btcec.NewPrivateKey()
	if err != nil {
		return nil, err
	}
	ellE, err := EllSwiftEncode(ePriv)
	if err != nil {
		return nil, err
	}
	sPriv, err := btcec.NewPrivateKey()
	if err != nil {
		return nil, err
	}
	ellS, err := EllSwiftEncode(sPriv)
	if err != nil {
		return nil, err
	}
	var staticXOnly [32]byte
	copy(staticXOnly[:], schnorr.SerializePubKey(sPriv.PubKey()))

	// e
	st.mixHash(ellE[:])

	// ee
	eeShared, err := EllSwiftECDH(ellRe, ellE, ePriv, true)
	if err != nil {
		return nil, err
	}
	if err := st.mixKey(eeShared[:]); err != nil {
		return nil, err
	}

	// s (encrypted 64 -> 80 bytes)
	encS := st.encryptAndHash(ellS[:])

	// es
	esShared, err := EllSwiftECDH(ellRe, ellS, sPriv, true)
	if err != nil {
		return nil, err
	}
	if err := st.mixKey(esShared[:]); err != nil {
		return nil, err
	}

	// SIGNATURE_NOISE_MESSAGE (74 -> 90 bytes)
	now := uint32(time.Now().UTC().Unix())
	validFrom := now
	if validFrom > 60 {
		validFrom -= 60
	}
	notValidAfter := now + 365*24*3600
	cert, err := BuildSV2SignatureNoiseMessage(authorityPriv, staticXOnly, validFrom, notValidAfter)
	if err != nil {
		return nil, err
	}
	encCert := st.encryptAndHash(cert[:])

	// Assemble and send 234-byte Act 2
	var act2 [SV2NoiseAct2Len]byte
	copy(act2[0:64], ellE[:])
	copy(act2[64:144], encS)
	copy(act2[144:234], encCert)
	if _, err := rw.Write(act2[:]); err != nil {
		return nil, fmt.Errorf("sv2 noise act 2 write: %w", err)
	}

	// Split transport keys: Responder decrypts with k1 (initiator->responder), encrypts with k2 (responder->initiator)
	k1, k2 := noiseHKDF2(st.ck[:], nil)
	decCS, err := newSV2CipherState(k1)
	if err != nil {
		return nil, err
	}
	encCS, err := newSV2CipherState(k2)
	if err != nil {
		return nil, err
	}
	return &sv2NoiseConn{rw: rw, enc: encCS, dec: decCS}, nil
}

// SV2NoiseInitiatorHandshake executes the client side of SRI's Noise NX handshake.
// If expectedAuthorityXOnly is non-nil, the server's BIP340 Schnorr certificate is strictly verified.
func SV2NoiseInitiatorHandshake(rw io.ReadWriter, expectedAuthorityXOnly *[32]byte) (*sv2NoiseConn, error) {
	ePriv, err := btcec.NewPrivateKey()
	if err != nil {
		return nil, err
	}
	ellE, err := EllSwiftEncode(ePriv)
	if err != nil {
		return nil, err
	}

	st := newSV2HandshakeState()
	st.mixHash(ellE[:])
	st.encryptAndHash(nil)

	if _, err := rw.Write(ellE[:]); err != nil {
		return nil, fmt.Errorf("sv2 noise act 1 write: %w", err)
	}

	var act2 [SV2NoiseAct2Len]byte
	if _, err := io.ReadFull(rw, act2[:]); err != nil {
		return nil, fmt.Errorf("sv2 noise act 2 read: %w", err)
	}

	var ellRe [64]byte
	copy(ellRe[:], act2[0:64])
	st.mixHash(ellRe[:])

	// ee
	eeShared, err := EllSwiftECDH(ellE, ellRe, ePriv, false)
	if err != nil {
		return nil, err
	}
	if err := st.mixKey(eeShared[:]); err != nil {
		return nil, err
	}

	// s
	plainS, err := st.decryptAndHash(act2[64:144])
	if err != nil {
		return nil, fmt.Errorf("sv2 noise decrypt static key: %w", err)
	}
	if len(plainS) != 64 {
		return nil, errors.New("sv2 noise: invalid static key len")
	}
	var ellRs [64]byte
	copy(ellRs[:], plainS)

	// es
	esShared, err := EllSwiftECDH(ellE, ellRs, ePriv, false)
	if err != nil {
		return nil, err
	}
	if err := st.mixKey(esShared[:]); err != nil {
		return nil, err
	}

	// cert
	plainCert, err := st.decryptAndHash(act2[144:234])
	if err != nil {
		return nil, fmt.Errorf("sv2 noise decrypt cert: %w", err)
	}
	if expectedAuthorityXOnly != nil {
		staticXOnly := EllSwiftDecodeX(ellRs)
		now := uint32(time.Now().UTC().Unix())
		if err := VerifySV2SignatureNoiseMessage(plainCert, staticXOnly, *expectedAuthorityXOnly, now); err != nil {
			return nil, err
		}
	}

	// Split transport keys: Initiator encrypts with k1, decrypts with k2
	k1, k2 := noiseHKDF2(st.ck[:], nil)
	encCS, err := newSV2CipherState(k1)
	if err != nil {
		return nil, err
	}
	decCS, err := newSV2CipherState(k2)
	if err != nil {
		return nil, err
	}
	return &sv2NoiseConn{rw: rw, enc: encCS, dec: decCS}, nil
}

// isLikelyPlaintextSV2Setup checks if the first 6 bytes look like an unencrypted SV2 SetupConnection header.
func isLikelyPlaintextSV2Setup(hdr [6]byte) bool {
	if hdr[0] != 0x00 || hdr[1] != 0x00 || hdr[2] != SV2MsgSetupConnection {
		return false
	}
	pldLen := int(hdr[3]) | (int(hdr[4]) << 8) | (int(hdr[5]) << 16)
	return pldLen >= 6 && pldLen <= 4096
}

// sv2FrameExtensionType returns 0x8000 (channel_msg bit set) for SV2 channel-scoped
// messages per SV2 Spec 03-Protocol-Overview §3.2.1 & 08-Message-Types.md, else 0x0000.
func sv2FrameExtensionType(msgType uint8) uint16 {
	if msgType == 0x03 || (msgType >= 0x15 && msgType <= 0x24) {
		return 0x8000
	}
	return 0x0000
}
