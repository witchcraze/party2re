package gvg

import (
	"context"
	"encoding/json"
	"time"

	"github.com/valkey-io/valkey-go"
)

const kickReceiptKeyPrefix = "party2:gvg:kick:"

func (v *ValkeyRoomRepository) getKickReceipt(ctx context.Context, roomID, targetID string) (kickReceipt, error) {
	key := kickReceiptKeyPrefix + roomID + ":" + targetID
	raw, err := v.client.Do(ctx, v.client.B().Get().Key(key).Build()).ToString()
	if valkey.IsValkeyNil(err) {
		return kickReceipt{}, nil
	}
	var receipt kickReceipt
	if err == nil {
		err = json.Unmarshal([]byte(raw), &receipt)
	}
	return receipt, err
}

func (v *ValkeyRoomRepository) saveKickReceipt(ctx context.Context, roomID string, receipt kickReceipt) error {
	raw, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	key := kickReceiptKeyPrefix + roomID + ":" + receipt.TargetID
	expiry := receipt.Until.Add(lobbyIdleTimeout - KickActionWait)
	return v.client.Do(ctx, v.client.B().Set().Key(key).Value(string(raw)).Pxat(expiry).Build()).Error()
}

func (m *MemoryRoomRepository) getKickReceipt(_ context.Context, roomID, targetID string) (kickReceipt, error) { //lint:ignore production-deadcode tracked in #3408
	m.mu.RLock()
	defer m.mu.RUnlock()
	receipt := m.kicks[[2]string{roomID, targetID}]
	if !time.Now().Before(receipt.Until.Add(lobbyIdleTimeout - KickActionWait)) {
		return kickReceipt{}, nil
	}
	return receipt, nil
}

func (m *MemoryRoomRepository) saveKickReceipt(_ context.Context, roomID string, receipt kickReceipt) error { //lint:ignore production-deadcode tracked in #3408
	m.mu.Lock()
	defer m.mu.Unlock()
	m.kicks[[2]string{roomID, receipt.TargetID}] = receipt
	return nil
}
