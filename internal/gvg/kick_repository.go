package gvg

import (
	"context"
	"encoding/json"

	"github.com/valkey-io/valkey-go"
)

// A kick is kept as long as its room may be, so that a retry replays it and writes its log rows once.
const kickReceiptKeyPrefix = "party2:gvg:kick:"

type kickReceiptRepository interface {
	getKickReceipt(ctx context.Context, roomID, targetID string) (kickReceipt, error)
	saveKickReceipt(ctx context.Context, roomID string, receipt kickReceipt) error
}

var _ kickReceiptRepository = (*ValkeyRoomRepository)(nil)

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
	return v.client.Do(ctx, v.client.B().Set().Key(key).Value(string(raw)).Pxat(receipt.expiry(v.safetyTTL)).Build()).Error()
}
