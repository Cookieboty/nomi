package bots

// triggerAdmission identifies a durable source of a scheduler admission.
type triggerAdmission struct {
	inboxID      string
	scheduleKey  string
	previousFire int64
	fireAt       int64
}

// admitTrigger commits the source receipt with the queued run or buffer mutation.
// A false result means this delivery or schedule occurrence was already handled.
func (s *Store) admitTrigger(source triggerAdmission, botID string, run *BotRun, bufferKey, bufferJSON string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if source == (triggerAdmission{}) && bufferKey == "" {
		if run == nil {
			return true, nil
		}
		var err error
		*run, err = s.insertRun(s.db, *run)
		return err == nil, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	switch {
	case source.inboxID != "":
		result, err := tx.Exec(`
    INSERT INTO bot_trigger_deliveries(inbox_id, bot_id)
    SELECT id, ? FROM bot_trigger_inbox WHERE id = ? AND status = 'pending'
    ON CONFLICT(inbox_id, bot_id) DO NOTHING
  `, botID, source.inboxID)
		if err != nil {
			return false, err
		}
		if n, err := result.RowsAffected(); n == 0 || err != nil {
			return false, err
		}
	case source.scheduleKey != "":
		result, err := tx.Exec(`
    INSERT INTO bot_trigger_state(key, last_fire_at, buffer_json, updated_at)
    VALUES (?, ?, '', ?)
    ON CONFLICT(key) DO UPDATE SET last_fire_at = excluded.last_fire_at, updated_at = excluded.updated_at
    WHERE last_fire_at = ? AND last_fire_at != excluded.last_fire_at
  `, source.scheduleKey, source.fireAt, s.now(), source.previousFire)
		if err != nil {
			return false, err
		}
		if n, err := result.RowsAffected(); n == 0 || err != nil {
			return false, err
		}
	}
	if run != nil {
		*run, err = s.insertRun(tx, *run)
		if err != nil {
			return false, err
		}
	}
	if bufferKey != "" {
		if err := s.saveTriggerBuffer(tx, bufferKey, bufferJSON); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}
