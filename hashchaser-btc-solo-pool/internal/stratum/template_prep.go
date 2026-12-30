package stratum

import (
	"encoding/hex"
	"math"
	"strconv"
	"time"

	"github.com/HashChaserUK/hcuk-umbrel-pool/hashchaser-btc-solo-pool/internal/bitcoin"
)

// PreparedTemplate holds pre-computed per-template data shared across all connected miners,
// avoiding redundant merkle branch decoding and SQLite Trusted Pool queries per client.
type PreparedTemplate struct {
	Template         *bitcoin.BlockTemplate
	MerkleBranch     [][32]byte
	MerkleBranchHex  []string
	PrevHashInternal [32]byte
	StratumPrevHash  string
	NBits            uint32
	HasWitness       bool
	CustomTag        string
	FamilyMode       string
	FamilyShares     []bitcoin.MinerShareRecord
	HasFamilySnap    bool
	TotalFeesSats    int64
	BuiltAt          time.Time
}

// SwitchSample records exact millisecond timings for one new-block template switch.
type SwitchSample struct {
	Height             int64   `json:"height"`
	WakeSource         string  `json:"wake_source"`
	Timestamp          int64   `json:"ts"`
	DetectToTemplateMs float64 `json:"detect_to_template_ms"`
	BroadcastMs        float64 `json:"broadcast_ms"`
	TotalSwitchMs      float64 `json:"total_switch_ms"`
	ClientsNotified    int     `json:"clients_notified"`
	EmptyPreview       bool    `json:"empty_preview,omitempty"`
	EmptyPreviewMs     float64 `json:"empty_preview_ms,omitempty"`
	FullTemplateMs     float64 `json:"full_template_ms,omitempty"`
}

// SwitchTelemetry exposes live block-template switch speed & wake-source transparency to the UI.
type SwitchTelemetry struct {
	WakeSource             string         `json:"wake_source"`
	ZMQEnabled             bool           `json:"zmq_enabled"`
	ZMQConnected           bool           `json:"zmq_connected"`
	ZMQEndpoint            string         `json:"zmq_endpoint"`
	ZMQError               string         `json:"zmq_error,omitempty"`
	LongPollActive         bool           `json:"longpoll_active"`
	LastBlockHeight        int64          `json:"last_block_height"`
	LastSwitchAt           int64          `json:"last_switch_at"`
	DetectToTemplateMs     float64        `json:"detect_to_template_ms"`
	BroadcastMs            float64        `json:"broadcast_ms"`
	TotalSwitchMs          float64        `json:"total_switch_ms"`
	ClientsNotified        int            `json:"clients_notified"`
	AvgDetectToTemplateMs  float64        `json:"avg_detect_to_template_ms"`
	AvgBroadcastMs         float64        `json:"avg_broadcast_ms"`
	AvgTotalSwitchMs       float64        `json:"avg_total_switch_ms"`
	MidBlockRefreshes      int64          `json:"mid_block_refreshes"`
	EmptyPreviewMs         float64        `json:"empty_preview_ms"`
	LastFullTemplateMs     float64        `json:"last_full_template_ms"`
	LastSwitchEmptyPreview bool           `json:"last_switch_empty_preview"`
	RecentSwitches         []SwitchSample `json:"recent_switches"`
}

func roundMs(d time.Duration) float64 {
	return math.Round((float64(d.Microseconds())/1000.0)*100) / 100
}

// PrepareTemplate pre-computes merkle branch, header fields, and Trusted Pool SQLite snapshot ONCE per template.
func (e *PoolEngine) PrepareTemplate(tpl *bitcoin.BlockTemplate) (*PreparedTemplate, error) {
	if tpl == nil {
		return nil, nil
	}
	txids := make([][32]byte, 0, len(tpl.Transactions))
	var totalFees int64
	for _, tx := range tpl.Transactions {
		totalFees += tx.Fee
		if h, err := decodeTxidInternal(tx.TxID); err == nil {
			txids = append(txids, h)
		}
	}
	merkleBranch := bitcoin.ComputeMerkleBranch(txids)
	branchHex := make([]string, len(merkleBranch))
	for i, h := range merkleBranch {
		branchHex[i] = hex.EncodeToString(h[:])
	}
	prevInternal, err := decodeTxidInternal(tpl.PreviousBlockHash)
	if err != nil {
		return nil, err
	}
	stratumPrev, err := bitcoin.StratumPrevHash(tpl.PreviousBlockHash)
	if err != nil {
		return nil, err
	}
	nbitsVal, err := strconv.ParseUint(tpl.Bits, 16, 32)
	if err != nil {
		return nil, err
	}

	s := e.Settings()
	mode := s.FamilyMode
	if !isValidFamilyMode(mode) {
		mode = "solo"
	}
	var famShares []bitcoin.MinerShareRecord
	hasFam := false
	if e.db != nil {
		switch mode {
		case "prop":
			famShares, _ = e.db.GetFamilySharesPROP()
			hasFam = true
		case "pplns", "bonus":
			famShares, _ = e.db.GetFamilySharesPPLNS(s.FamilyPPLNSWindow)
			hasFam = true
		}
	}

	return &PreparedTemplate{
		Template:         tpl,
		MerkleBranch:     merkleBranch,
		MerkleBranchHex:  branchHex,
		PrevHashInternal: prevInternal,
		StratumPrevHash:  stratumPrev,
		NBits:            uint32(nbitsVal),
		HasWitness:       e.Coin() != "bch" && tpl.DefaultWitnessCommitment != "",
		CustomTag:        s.CustomTag,
		FamilyMode:       mode,
		FamilyShares:     famShares,
		HasFamilySnap:    hasFam,
		TotalFeesSats:    totalFees,
		BuiltAt:          time.Now().UTC(),
	}, nil
}
