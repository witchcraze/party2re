package pvp

import (
	"encoding/json"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

type storedRoomDetail struct {
	RoomDetail
	BattleActors map[string]*corebattle.LifetimeActor `json:"battle_actors,omitempty"`
}

func storeRoomDetail(d RoomDetail) storedRoomDetail {
	stored := storedRoomDetail{RoomDetail: d}
	for _, m := range d.Members {
		if m.battleActor == nil {
			continue
		}
		if stored.BattleActors == nil {
			stored.BattleActors = make(map[string]*corebattle.LifetimeActor)
		}
		stored.BattleActors[m.CharacterID] = m.battleActor
	}
	return stored
}

func (d storedRoomDetail) restore() RoomDetail {
	for i := range d.Members {
		d.Members[i].battleActor = d.BattleActors[d.Members[i].CharacterID]
	}
	return d.RoomDetail
}

type storedTransition struct {
	*transitionFields
	Detail storedRoomDetail
}

type transitionFields Transition

func (t Transition) MarshalJSON() ([]byte, error) {
	return json.Marshal(storedTransition{transitionFields: (*transitionFields)(&t), Detail: storeRoomDetail(t.Detail)})
}

func (t *Transition) UnmarshalJSON(data []byte) error {
	d := storedTransition{transitionFields: (*transitionFields)(t)}
	if err := json.Unmarshal(data, &d); err != nil {
		return err
	}
	t.Detail = d.Detail.restore()
	return nil
}
