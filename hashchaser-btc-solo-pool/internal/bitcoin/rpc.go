package bitcoin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync/atomic"
	"time"
)

type RPCClient struct {
	coin           string
	url            string
	user           string
	pass           string
	client         *http.Client
	longPollClient *http.Client
	reqID          atomic.Int64
}

func NewRPCClient(host string, port int, user, pass string) *RPCClient {
	return &RPCClient{
		coin: "btc",
		url:  fmt.Sprintf("http://%s:%d/", host, port),
		user: user,
		pass: pass,
		client: &http.Client{
			Transport: newRPCTransport(),
			Timeout:   15 * time.Second,
		},
		longPollClient: &http.Client{
			Transport: newRPCTransport(),
			Timeout:   0, // controlled by context timeout for getblocktemplate longpollid
		},
	}
}

// newRPCTransport keeps a small pool of persistent keep-alive HTTP connections to
// Bitcoin Core so hot-path RPCs (getblocktemplate, getbestblockhash) skip TCP setup.
func newRPCTransport() *http.Transport {
	return &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		MaxIdleConns:        16,
		MaxIdleConnsPerHost: 8,
		IdleConnTimeout:     90 * time.Second,
	}
}

type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int64  `json:"id"`
	Method  string `json:"method"`
	Params  []any  `json:"params"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	Result json.RawMessage `json:"result"`
	Error  *rpcError       `json:"error"`
	ID     int64           `json:"id"`
}

func (c *RPCClient) callWithClient(ctx context.Context, hc *http.Client, method string, params []any, out any) error {
	if params == nil {
		params = []any{}
	}
	body, err := json.Marshal(rpcRequest{
		JSONRPC: "1.0",
		ID:      c.reqID.Add(1),
		Method:  method,
		Params:  params,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.user != "" || c.pass != "" {
		req.SetBasicAuth(c.user, c.pass)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	var rpcResp rpcResponse
	if err := json.Unmarshal(raw, &rpcResp); err != nil {
		return fmt.Errorf("rpc %s HTTP %d: %w (body: %s)", method, resp.StatusCode, err, string(raw))
	}
	if rpcResp.Error != nil {
		return fmt.Errorf("rpc %s error %d: %s", method, rpcResp.Error.Code, rpcResp.Error.Message)
	}
	if out != nil && len(rpcResp.Result) > 0 && string(rpcResp.Result) != "null" {
		if err := json.Unmarshal(rpcResp.Result, out); err != nil {
			return fmt.Errorf("rpc %s unmarshal result: %w", method, err)
		}
	}
	return nil
}

func (c *RPCClient) Call(ctx context.Context, method string, params []any, out any) error {
	return c.callWithClient(ctx, c.client, method, params, out)
}

// CallSlow is for background, off-request-path RPCs that may legitimately take longer
// than the 15 s client timeout (for example getdigidollarstats on a pruned DigiByte
// node, which falls back to a full UTXO-set scan). The deadline comes only from ctx.
func (c *RPCClient) CallSlow(ctx context.Context, method string, params []any, out any) error {
	return c.callWithClient(ctx, c.longPollClient, method, params, out)
}

type BlockchainInfo struct {
	Chain                string             `json:"chain"`
	Blocks               int64              `json:"blocks"`
	Headers              int64              `json:"headers"`
	BestBlockHash        string             `json:"bestblockhash"`
	Difficulty           float64            `json:"difficulty"`
	Difficulties         map[string]float64 `json:"difficulties,omitempty"`
	VerificationProgress float64            `json:"verificationprogress"`
	InitialBlockDownload bool               `json:"initialblockdownload"`
	Pruned               bool               `json:"pruned"`
}

// EffectiveDifficulty returns the active PoW difficulty for the pool's coin.
// On DigiByte (multi-algo), this reads difficulties["sha256d"] rather than the
// tip block's algorithm difficulty.
func (b *BlockchainInfo) EffectiveDifficulty(coin string) float64 {
	if b == nil {
		return 0
	}
	if coin == "dgb" && b.Difficulties != nil {
		if d, ok := b.Difficulties["sha256d"]; ok && d > 0 {
			return d
		}
	}
	return b.Difficulty
}

type BlockHeader struct {
	Hash       string  `json:"hash"`
	Height     int64   `json:"height"`
	Time       int64   `json:"time"`
	MedianTime int64   `json:"mediantime"`
	Difficulty float64 `json:"difficulty"`
	Bits       string  `json:"bits"`
	PowAlgo    string  `json:"pow_algo,omitempty"`
	PowAlgoID  int     `json:"pow_algo_id,omitempty"`
}

type TemplateTx struct {
	Data string `json:"data"`
	TxID string `json:"txid"`
	Hash string `json:"hash"`
	Fee  int64  `json:"fee"`
}

type BlockTemplate struct {
	Version                  uint32       `json:"version"`
	PreviousBlockHash        string       `json:"previousblockhash"`
	Transactions             []TemplateTx `json:"transactions"`
	CoinbaseValue            int64        `json:"coinbasevalue"`
	Target                   string       `json:"target"`
	Bits                     string       `json:"bits"`
	Height                   int64        `json:"height"`
	CurTime                  uint32       `json:"curtime"`
	MinTime                  uint32       `json:"mintime"`
	LongPollID               string       `json:"longpollid"`
	DefaultWitnessCommitment string       `json:"default_witness_commitment"`
	PowAlgo                  string       `json:"pow_algo,omitempty"`
	PowAlgoID                int          `json:"pow_algo_id,omitempty"`
}

func (c *RPCClient) GetBlockchainInfo(ctx context.Context) (*BlockchainInfo, error) {
	var info BlockchainInfo
	if err := c.Call(ctx, "getblockchaininfo", nil, &info); err != nil {
		return nil, err
	}
	return &info, nil
}

// SetCoin sets the active coin profile ("btc", "bch", or "dgb").
// BCH omits the "segwit" GBT rule; DGB requests the "sha256d" algorithm.
func (c *RPCClient) SetCoin(coin string) {
	switch coin {
	case "bch":
		c.coin = "bch"
	case "dgb":
		c.coin = "dgb"
	case "scrypt", "ltc":
		c.coin = "scrypt"
	case "soq":
		c.coin = "soq"
	default:
		c.coin = "btc"
	}
}

func (c *RPCClient) gbtRules() []string {
	switch c.coin {
	case "bch":
		return []string{}
	case "scrypt":
		return []string{"mweb", "segwit"}
	default:
		return []string{"segwit"}
	}
}

func (c *RPCClient) validateTemplateForCoin(tpl *BlockTemplate) error {
	if c.coin != "dgb" || tpl == nil {
		return nil
	}
	if tpl.PowAlgo != "" && tpl.PowAlgo != "sha256d" {
		return fmt.Errorf("digibyte getblocktemplate returned algo %q (want sha256d)", tpl.PowAlgo)
	}
	if (tpl.Version & DGBBlockVersionAlgoMask) != DGBBlockVersionSHA256D {
		return fmt.Errorf("digibyte template version 0x%08x missing SHA256D algo bits (want 0x%04x)", tpl.Version, DGBBlockVersionSHA256D)
	}
	return nil
}

func (c *RPCClient) GetBlockTemplate(ctx context.Context) (*BlockTemplate, error) {
	var tpl BlockTemplate
	req := map[string]any{"rules": c.gbtRules()}
	params := []any{req}
	if c.coin == "dgb" {
		params = append(params, "sha256d")
	}
	if err := c.Call(ctx, "getblocktemplate", params, &tpl); err != nil {
		return nil, err
	}
	if err := c.validateTemplateForCoin(&tpl); err != nil {
		return nil, err
	}
	return &tpl, nil
}

// GetBlockTemplateLongPoll blocks on the node until a new block or significant template change occurs.
func (c *RPCClient) GetBlockTemplateLongPoll(ctx context.Context, longPollID string) (*BlockTemplate, error) {
	var tpl BlockTemplate
	req := map[string]any{"rules": c.gbtRules()}
	if longPollID != "" {
		req["longpollid"] = longPollID
	}
	params := []any{req}
	if c.coin == "dgb" {
		params = append(params, "sha256d")
	}
	if err := c.callWithClient(ctx, c.longPollClient, "getblocktemplate", params, &tpl); err != nil {
		return nil, err
	}
	if err := c.validateTemplateForCoin(&tpl); err != nil {
		return nil, err
	}
	return &tpl, nil
}

// GetBestBlockHash returns the current chain tip hash (display/RPC byte order), a
// sub-millisecond call used as the lightweight safety check while ZMQ is live.
func (c *RPCClient) GetBestBlockHash(ctx context.Context) (string, error) {
	var h string
	if err := c.Call(ctx, "getbestblockhash", nil, &h); err != nil {
		return "", err
	}
	return h, nil
}

func (c *RPCClient) GetBlockHash(ctx context.Context, height int64) (string, error) {
	var h string
	if err := c.Call(ctx, "getblockhash", []any{height}, &h); err != nil {
		return "", err
	}
	return h, nil
}

func (c *RPCClient) GetBlockHeader(ctx context.Context, hash string) (*BlockHeader, error) {
	var hdr BlockHeader
	if err := c.Call(ctx, "getblockheader", []any{hash, true}, &hdr); err != nil {
		return nil, err
	}
	return &hdr, nil
}

func (c *RPCClient) SubmitBlock(ctx context.Context, blockHex string) (string, error) {
	var res string
	if err := c.Call(ctx, "submitblock", []any{blockHex}, &res); err != nil {
		return "", err
	}
	// Bitcoin Core returns null (empty string here) on acceptance, or a rejection reason string.
	return res, nil
}

func (c *RPCClient) GetBlockCount(ctx context.Context) (int64, error) {
	var n int64
	if err := c.Call(ctx, "getblockcount", nil, &n); err != nil {
		return 0, err
	}
	return n, nil
}

// MempoolInfo is the subset of getmempoolinfo shown on the BCH pool (BCH beta.2).
type MempoolInfo struct {
	Size          int64   `json:"size"`
	Bytes         int64   `json:"bytes"`
	Usage         int64   `json:"usage"`
	MaxMempool    int64   `json:"maxmempool"`
	MempoolMinFee float64 `json:"mempoolminfee"`
}

func (c *RPCClient) GetMempoolInfo(ctx context.Context) (*MempoolInfo, error) {
	var m MempoolInfo
	if err := c.Call(ctx, "getmempoolinfo", nil, &m); err != nil {
		return nil, err
	}
	return &m, nil
}
