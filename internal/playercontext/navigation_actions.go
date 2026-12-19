package playercontext

import "context"

func (s *Service) Enter(ctx context.Context, playerID, actorID, destination string) (Selection, error) {
	return s.navigate(ctx, playerID, actorID, func(r Result) (Selection, error) {
		if err := s.Enterable(ctx, r, destination); err != nil {
			return Selection{}, err
		}
		n := Selection{Destination: destination}
		if d := s.scenes[destination]; d.InheritsSubject && r.Navigation != nil && r.Navigation.Selection.Destination == d.Parent {
			n.Subject = r.Navigation.Selection.Subject
		}
		return n, nil
	})
}

// EnterHome moves to targetID's home from any non-confined scene, falling back
// to the actor's own home when targetID is empty, the actor itself, or absent
// (legacy ＠ほーむ>name, lib/system.cgi:418-432).
func (s *Service) EnterHome(ctx context.Context, playerID, actorID, targetID string) (Selection, error) {
	return s.navigate(ctx, playerID, actorID, func(r Result) (Selection, error) {
		if err := s.Enterable(ctx, r, "home"); err != nil {
			return Selection{}, err
		}
		if targetID == "" || targetID == actorID || !navigationID.MatchString(targetID) {
			return Selection{Destination: "home"}, nil
		}
		d := s.scenes["home"]
		_, available, err := d.observeSubject(ctx, actorID, targetID)
		if err != nil {
			return Selection{}, err
		}
		if !available {
			return Selection{Destination: "home"}, nil
		}
		return Selection{Destination: "home", Subject: Subject{Kind: "home", ID: targetID}}, nil
	})
}

func (s *Service) Select(ctx context.Context, playerID, actorID string, subject Subject) (Selection, error) {
	return s.navigate(ctx, playerID, actorID, func(r Result) (Selection, error) {
		n := r.Navigation.Selection
		d, ok := s.scenes[n.Destination]
		if d.Confined {
			return Selection{}, ErrInvalidSelection
		}
		if err := qualify(ctx, d, r.Snapshot.Character); err != nil {
			return Selection{}, err
		}
		if !ok || d.InheritsSubject || d.SubjectKind == "" || d.ID == "home" || d.SubjectKind != subject.Kind || !navigationID.MatchString(subject.ID) {
			return Selection{}, ErrInvalidSelection
		}
		_, available, err := d.observeSubject(ctx, actorID, subject.ID)
		if err != nil {
			return Selection{}, err
		}
		if !available {
			return Selection{}, ErrSelectionNotFound
		}
		return Selection{Destination: n.Destination, Subject: subject}, nil
	})
}

func (s *Service) Page(ctx context.Context, playerID, actorID string, p PageParams) (Selection, error) {
	return s.navigate(ctx, playerID, actorID, func(r Result) (Selection, error) {
		n := r.Navigation.Selection
		d, ok := s.scenes[n.Destination]
		if err := qualify(ctx, d, r.Snapshot.Character); err != nil {
			return Selection{}, err
		}
		if !ok || !d.Pageable || p.Destination != n.Destination || n.Subject != (Subject{}) || (p.Cursor != nil && !d.CursorPageable) {
			return Selection{}, ErrInvalidSelection
		}
		if p.Limit == 0 {
			p.Limit = 20
		}
		n.Offset, n.Limit = p.Offset, p.Limit
		n.Cursor = p.Cursor
		return n, nil
	})
}

func (s *Service) Back(ctx context.Context, playerID, actorID string) (Selection, error) {
	return s.navigate(ctx, playerID, actorID, func(r Result) (Selection, error) {
		n := r.Navigation.Selection
		d, ok := s.scenes[n.Destination]
		if d.Confined {
			return Selection{Destination: d.Parent}, nil
		}
		if n.Subject != (Subject{}) && d.InheritsSubject {
			return Selection{Destination: d.Parent, Subject: n.Subject}, nil
		}
		if n.Subject != (Subject{}) {
			return Selection{Destination: n.Destination}, nil
		}
		if !ok {
			return Selection{}, ErrInvalidSelection
		}
		if d.Parent == "" {
			return Selection{Destination: LocationTown}, nil
		}
		return Selection{Destination: d.Parent}, nil
	})
}
