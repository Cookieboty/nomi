package remotepeers

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/security"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/utils"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/hostports"
)

const (
	peersDirName  = "remote-peers"
	peersFileName = "peers.json"
)

type peersFile struct {
	Version int          `json:"version"`
	Peers   []PeerRecord `json:"peers"`
}

type peerSecrets struct {
	Token       string
	RelayKey    string
	RelayAccess string
}

func keyringTokenKey(id string) string       { return "remote-peer-token:" + id }
func keyringRelayKey(id string) string       { return "remote-peer-relay:" + id }
func keyringRelayAccessKey(id string) string { return "remote-peer-relay-access:" + id }

type peerStore struct {
	path string
	mu   sync.Mutex
	list []PeerRecord
}

func newPeerStore(userData string) *peerStore {
	s := &peerStore{
		path: filepath.Join(userData, peersDirName, peersFileName),
	}
	s.load()
	return s
}

func (s *peerStore) load() {
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	var f peersFile
	if json.Unmarshal(raw, &f) != nil {
		return
	}
	for _, p := range f.Peers {
		if p.ID != "" {
			s.list = append(s.list, p)
		}
	}
}

func (s *peerStore) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	f := peersFile{Version: 1, Peers: s.list}
	if f.Peers == nil {
		f.Peers = []PeerRecord{}
	}
	raw, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	return utils.WritePrivateFileAtomic(s.path, append(raw, '\n'))
}

func (s *peerStore) all() []PeerRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]PeerRecord, len(s.list))
	copy(out, s.list)
	return out
}

func (s *peerStore) get(id string) (PeerRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.list {
		if p.ID == id {
			return p, true
		}
	}
	return PeerRecord{}, false
}

func (s *peerStore) upsert(p PeerRecord, sec *peerSecrets) error {
	if sec != nil {
		if sec.Token != "" {
			if err := security.KeyringSetFor(hostports.GoProductName, keyringTokenKey(p.ID), sec.Token); err != nil {
				return err
			}
		}
		if sec.RelayKey != "" {
			if err := security.KeyringSetFor(hostports.GoProductName, keyringRelayKey(p.ID), sec.RelayKey); err != nil {
				return err
			}
		}
		if sec.RelayAccess != "" {
			if err := security.KeyringSetFor(hostports.GoProductName, keyringRelayAccessKey(p.ID), sec.RelayAccess); err != nil {
				return err
			}
			p.HasRelayAccess = true
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.list {
		if s.list[i].ID == p.ID {
			if p.Name == "" {
				p.Name = s.list[i].Name
			}
			if p.TLSPin == "" {
				p.TLSPin = s.list[i].TLSPin
			}
			if len(p.LANAddresses) == 0 {
				p.LANAddresses = s.list[i].LANAddresses
				p.LANPort = s.list[i].LANPort
			}
			if p.AdvertisedHost == "" {
				p.AdvertisedHost = s.list[i].AdvertisedHost
				p.AdvertisedPort = s.list[i].AdvertisedPort
			}
			if p.Hostname == "" {
				p.Hostname = s.list[i].Hostname
			}
			if !p.HasRelayAccess && sec == nil {
				p.HasRelayAccess = s.list[i].HasRelayAccess
			}
			s.list[i] = p
			return s.saveLocked()
		}
	}
	s.list = append(s.list, p)
	return s.saveLocked()
}

func (s *peerStore) patch(id string, fn func(*PeerRecord)) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.list {
		if s.list[i].ID == id {
			fn(&s.list[i])
			_ = s.saveLocked()
			return true
		}
	}
	return false
}

func (s *peerStore) remove(id string) bool {
	s.mu.Lock()
	idx := -1
	for i := range s.list {
		if s.list[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		s.mu.Unlock()
		return false
	}
	s.list = append(s.list[:idx:idx], s.list[idx+1:]...)
	_ = s.saveLocked()
	s.mu.Unlock()
	_ = security.KeyringDeleteFor(hostports.GoProductName, keyringTokenKey(id))
	_ = security.KeyringDeleteFor(hostports.GoProductName, keyringRelayKey(id))
	_ = security.KeyringDeleteFor(hostports.GoProductName, keyringRelayAccessKey(id))
	return true
}

func (s *peerStore) secrets(id string) peerSecrets {
	tok, _ := security.KeyringGetFor(hostports.GoProductName, keyringTokenKey(id))
	rk, _ := security.KeyringGetFor(hostports.GoProductName, keyringRelayKey(id))
	ra, _ := security.KeyringGetFor(hostports.GoProductName, keyringRelayAccessKey(id))
	return peerSecrets{Token: tok, RelayKey: rk, RelayAccess: ra}
}
