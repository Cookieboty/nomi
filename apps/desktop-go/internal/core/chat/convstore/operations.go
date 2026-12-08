package convstore

import "context"

// Operation registers cancellable application work against the deletion fence.
// It does not authorize external data or grant filesystem access.
func (s *Store) Operation(ctx context.Context, id string) (context.Context, func(), error) {
	if !ValidID(id) {
		return nil, nil, ErrBadID
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if err := s.notDeleted(id); err != nil {
		return nil, nil, err
	}
	operation, cancel := context.WithCancel(ctx)
	if s.operations == nil {
		s.operations = map[string]map[*context.CancelFunc]bool{}
	}
	if s.operations[id] == nil {
		s.operations[id] = map[*context.CancelFunc]bool{}
	}
	key := &cancel
	s.operations[id][key] = true
	return operation, func() {
		cancel()
		s.opMu.Lock()
		defer s.opMu.Unlock()
		delete(s.operations[id], key)
		if len(s.operations[id]) == 0 {
			delete(s.operations, id)
		}
	}, nil
}
func (s *Store) cancelOperations(id string) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	for cancel := range s.operations[id] {
		(*cancel)()
	}
}

// CommitOperation linearizes external publication with every process/Store's
// deletion fence. A local cancellation registry alone cannot guard other Store
// instances (for example a native-history delete racing a contract ZIP export).
func (s *Store) CommitOperation(ctx context.Context, id string, publish func() error) error {
	if !ValidID(id) {
		return ErrBadID
	}
	done, err := s.lockStore()
	if err != nil {
		return err
	}
	defer done()
	if err = s.notDeleted(id); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return publish()
}
