package battle

// CallbackBinding is serializable table-construction data. Persist the selected
// Invocation with frozen command input, then rebuild the function catalog.
type CallbackBinding struct {
	CallbackEntry
	Invocation CallbackInvocation
}

// CallbackBindings returns full source order against the actual actor, including
// extended entries. This is metadata, not admission or ordinary cost payment.
func (s *LifetimeState) CallbackBindings(c *CallbackContext, d CallbackCatalog, job int) ([]CallbackBinding, error) {
	if s == nil || c == nil || s.actor(c.ActorID) == nil {
		return nil, ErrInvalidRequest
	}
	entries, err := s.callbackTable(c, d, job)
	if err != nil {
		return nil, err
	}
	bindings := make([]CallbackBinding, 0, len(entries))
	for _, entry := range entries {
		op := CallbackInvocation{Kind: "entry", EntryID: entry.ID}
		if entry.child != nil {
			op.GeneratedChildID, op.GeneratedChildMP = entry.child.ID, entry.child.MPCost
		}
		bindings = append(bindings, CallbackBinding{CallbackEntry: entry.CallbackEntry, Invocation: op})
	}
	return bindings, nil
}
