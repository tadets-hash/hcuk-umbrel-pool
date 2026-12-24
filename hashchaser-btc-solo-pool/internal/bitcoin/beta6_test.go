package bitcoin

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"io"
	"math"
	"net"
	"strconv"
	"testing"
	"time"
)

func TestZMQSubscriberReceivesHashblock(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	wantHash := make([]byte, 32)
	for i := range wantHash {
		wantHash[i] = byte(0x10 + i)
	}
	wantHex := hex.EncodeToString(wantHash)

	srvErr := make(chan error, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			srvErr <- err
			return
		}
		defer conn.Close()

		// Read client greeting
		var cg [64]byte
		if _, err := io.ReadFull(conn, cg[:]); err != nil {
			srvErr <- err
			return
		}
		// Send server greeting (ZMTP 3.0 NULL)
		sg := buildZMTPGreeting()
		sg[32] = 0x00
		if _, err := conn.Write(sg[:]); err != nil {
			srvErr <- err
			return
		}
		// Read client READY
		if _, _, err := zmtpReadFrame(conn); err != nil {
			srvErr <- err
			return
		}
		// Send server READY (PUB)
		ready := []byte{5, 'R', 'E', 'A', 'D', 'Y', 11}
		ready = append(ready, "Socket-Type"...)
		var vlen [4]byte
		binary.BigEndian.PutUint32(vlen[:], 3)
		ready = append(ready, vlen[:]...)
		ready = append(ready, "PUB"...)
		if err := zmtpWriteFrame(conn, zmtpFlagCommand, ready); err != nil {
			srvErr <- err
			return
		}
		// Read client subscription frame (0x01 + "hashblock")
		_, subPayload, err := zmtpReadFrame(conn)
		if err != nil {
			srvErr <- err
			return
		}
		if len(subPayload) == 0 || subPayload[0] != 0x01 || string(subPayload[1:]) != "hashblock" {
			srvErr <- io.ErrUnexpectedEOF
			return
		}
		// Publish a 3-part Bitcoin Core hashblock message: topic, 32-byte hash, 4-byte sequence
		if err := zmtpWriteFrame(conn, zmtpFlagMore, []byte("hashblock")); err != nil {
			srvErr <- err
			return
		}
		if err := zmtpWriteFrame(conn, zmtpFlagMore, wantHash); err != nil {
			srvErr <- err
			return
		}
		var seq [4]byte
		binary.LittleEndian.PutUint32(seq[:], 1)
		if err := zmtpWriteFrame(conn, 0x00, seq[:]); err != nil {
			srvErr <- err
			return
		}
		srvErr <- nil
		time.Sleep(150 * time.Millisecond)
	}()

	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(portStr)

	gotCh := make(chan string, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	sub := NewZMQSubscriber(host, port, "hashblock", func(blockHashHex string, _ time.Time) {
		select {
		case gotCh <- blockHashHex:
		default:
		}
	})
	go sub.Run(ctx)

	select {
	case got := <-gotCh:
		if got != wantHex {
			t.Fatalf("hashblock mismatch: got %s want %s", got, wantHex)
		}
	case <-ctx.Done():
		t.Fatalf("timed out waiting for ZMQ hashblock; status=%+v", sub.Status())
	}
	if err := <-srvErr; err != nil {
		t.Fatalf("mock ZMQ server error: %v", err)
	}
	cancel()
}

func TestComputeNetworkStatsDifficultyAndHalving(t *testing.T) {
	// Example: height 981,452 (epoch 486, 1,676 blocks into epoch, 340 remaining; halving epoch 4 -> next 1,050,000 -> 68,548 remaining)
	tipHeight := int64(981452)
	tipTime := int64(1798128000)
	// Suppose blocks are arriving slightly faster: 570s average -> +5.26% estimated adjustment
	blocksDone := tipHeight % DifficultyAdjustmentInterval // 1676
	epochStartTime := tipTime - blocksDone*570
	tipDiff := 110e12
	prevDiff := 105e12

	st := ComputeNetworkStats(tipHeight, tipTime, tipDiff, epochStartTime, prevDiff)
	if !st.Available {
		t.Fatalf("expected Available=true")
	}
	if st.EpochBlocksDone != 1676 || st.EpochBlocksRemaining != 340 {
		t.Fatalf("epoch blocks mismatch: done=%d rem=%d", st.EpochBlocksDone, st.EpochBlocksRemaining)
	}
	if math.Abs(st.AvgBlockTimeSec-570.0) > 0.2 {
		t.Fatalf("avg block time mismatch: got %.2f want 570", st.AvgBlockTimeSec)
	}
	wantEst := (600.0/570.0 - 1.0) * 100.0
	if math.Abs(st.EstimatedChangePct-wantEst) > 0.05 {
		t.Fatalf("estimated change mismatch: got %.2f want %.2f", st.EstimatedChangePct, wantEst)
	}
	wantPrev := ((tipDiff - prevDiff) / prevDiff) * 100.0
	if !st.HasPreviousChange || math.Abs(st.PreviousChangePct-wantPrev) > 0.05 {
		t.Fatalf("previous change mismatch: got %.2f want %.2f", st.PreviousChangePct, wantPrev)
	}
	if st.NextHalvingHeight != 1050000 || st.HalvingBlocksRemaining != 68548 {
		t.Fatalf("halving mismatch: next=%d rem=%d", st.NextHalvingHeight, st.HalvingBlocksRemaining)
	}
	if math.Abs(st.HalvingProgressPct-67.36) > 0.02 {
		t.Fatalf("halving pct mismatch: got %.2f want ~67.36", st.HalvingProgressPct)
	}
	if st.CurrentSubsidyBTC != 3.125 || st.NextSubsidyBTC != 1.5625 {
		t.Fatalf("subsidy mismatch: cur=%v next=%v", st.CurrentSubsidyBTC, st.NextSubsidyBTC)
	}
}
