package service

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var (
	ErrTransferPeerNotFound  = errors.New("target device not found")
	ErrTransferSelfTarget    = errors.New("cannot send to the same device")
	ErrTransferMissingText   = errors.New("text is required")
	ErrTransferMissingFile   = errors.New("file is required")
	ErrTransferNotFound      = errors.New("transfer not found")
	ErrTransferForbidden     = errors.New("transfer not permitted")
	ErrTransferClipboardKind = errors.New("unsupported clipboard kind")
	ErrTransferClipboardMime = errors.New("clipboard image must be an image file")
)

// TransferEvent is the payload pushed to devices over the SSE stream. It is
// also reused verbatim as the JSON `data:` frame, so the SSE `event:` name and
// the `type` field always match.
type TransferEvent struct {
	Type      string     `json:"type"` // welcome | peers | text | file-offer | ping
	ID        string     `json:"id,omitempty"`
	SelfID    string     `json:"selfId,omitempty"`
	ServerIPs []string   `json:"serverIps,omitempty"`
	Peers     []PeerView `json:"peers,omitempty"`
	From      *PeerView  `json:"from,omitempty"`
	Text      string     `json:"text,omitempty"`
	File      *FileView  `json:"file,omitempty"`
	Time      string     `json:"time,omitempty"`
}

// PeerView is the public description of a connected device.
type PeerView struct {
	ID       string `json:"id"`
	DeviceID string `json:"deviceId"`
	Name     string `json:"name"`
	Username string `json:"username"`
	Kind     string `json:"kind,omitempty"`
}

// FileView describes a file that has been staged for a recipient to download.
type FileView struct {
	TransferID    string `json:"transferId"`
	Name          string `json:"name"`
	Size          int64  `json:"size"`
	Mime          string `json:"mime,omitempty"`
	BatchID       string `json:"batchId,omitempty"`
	BatchTotal    int    `json:"batchTotal,omitempty"`
	BatchIndex    int    `json:"batchIndex,omitempty"`
	ClipboardKind string `json:"clipboardKind,omitempty"`
}

// TransferBatchMeta groups separately uploaded files into one logical message.
type TransferBatchMeta struct {
	ID    string
	Total int
	Index int
}

// TransferUploadMeta carries optional metadata for a staged upload.
type TransferUploadMeta struct {
	Batch         TransferBatchMeta
	ClipboardKind string
}

// TransferFile is an ephemeral file staged on disk for one recipient. Exported
// so the handler package can stream it back out.
type TransferFile struct {
	ID            string
	Name          string
	Mime          string
	Size          int64
	Path          string
	FromID        string
	ToID          string
	SenderUserID  int64
	ClipboardKind string
	createdAt     time.Time
}

type transferPeer struct {
	id          string // connectionId — the routing address, minted per SSE connection
	deviceID    string // client-persistent id (localStorage), stable across reconnects
	name        string
	username    string
	kind        string // mobile | tablet | desktop (client-reported), for the UI icon
	userID      int64
	connectedAt time.Time
	ch          chan TransferEvent
}

func (p *transferPeer) view() PeerView {
	return PeerView{ID: p.id, DeviceID: p.deviceID, Name: p.name, Username: p.username, Kind: p.kind}
}

// TransferService is an in-memory relay hub: it tracks the devices currently
// viewing the transfer page and fans text / file offers between them. A device
// is present for exactly as long as its SSE handler goroutine holds the
// subscription returned by Connect. No database is involved.
type TransferService struct {
	tmpDir   string
	now      func() time.Time
	fileTTL  time.Duration
	eventSeq uint64 // atomic

	mu    sync.Mutex
	peers map[string]*transferPeer // connectionId -> peer
	files map[string]*TransferFile // transferId    -> staged file

	serverIPOnce     sync.Once
	serverIPs        []string
	serverIPResolver func() []string
}

// NewTransferService builds a hub and starts the background temp-file sweep.
func NewTransferService(tmpDir string) *TransferService {
	s := newTransferService(tmpDir, time.Now, 15*time.Minute)
	go s.sweepLoop()
	return s
}

// NewTransferServiceWithDeps builds a hub without starting the sweep goroutine
// (used by tests, which drive SweepFiles directly).
func NewTransferServiceWithDeps(tmpDir string, now func() time.Time, fileTTL time.Duration) *TransferService {
	return newTransferService(tmpDir, now, fileTTL)
}

func newTransferService(tmpDir string, now func() time.Time, fileTTL time.Duration) *TransferService {
	if now == nil {
		now = time.Now
	}
	if fileTTL <= 0 {
		fileTTL = 15 * time.Minute
	}
	return &TransferService{
		tmpDir:           tmpDir,
		now:              now,
		fileTTL:          fileTTL,
		peers:            make(map[string]*transferPeer),
		files:            make(map[string]*TransferFile),
		serverIPResolver: localPhysicalIPv4Addrs,
	}
}

// Connect registers a device and returns its connection id, the events to
// replay immediately (a welcome frame), the live event channel, and a cancel
// closure the handler must defer. cancel removes the device and rebroadcasts
// the peer list, so a dropped SSE connection cleans itself up.
func (s *TransferService) Connect(deviceID, name, kind string, userID int64, username string) (string, []TransferEvent, <-chan TransferEvent, func()) {
	deviceID = strings.TrimSpace(deviceID)
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Device"
	}
	serverIPs := s.serverIPv4Addrs()
	selfID := randomID("conn-")
	if deviceID == "" {
		deviceID = selfID
	}
	peer := &transferPeer{
		id:          selfID,
		deviceID:    deviceID,
		name:        name,
		username:    username,
		kind:        sanitizeKind(kind),
		userID:      userID,
		connectedAt: s.now(),
		ch:          make(chan TransferEvent, 64),
	}

	s.mu.Lock()
	for id, existing := range s.peers {
		if existing.userID == userID && existing.deviceID == deviceID {
			delete(s.peers, id)
			close(existing.ch)
		}
	}
	s.peers[selfID] = peer
	replay := []TransferEvent{{
		Type:      "welcome",
		ID:        s.nextEventID(),
		SelfID:    selfID,
		ServerIPs: serverIPs,
		Time:      s.nowString(),
	}}
	// Deliver the current roster (to everyone, including this device) over the
	// channel; the handler writes `replay` first, so order is welcome -> peers.
	s.broadcastPeersLocked()
	s.mu.Unlock()

	cancel := func() {
		s.mu.Lock()
		if _, ok := s.peers[selfID]; ok {
			delete(s.peers, selfID)
			close(peer.ch)
			s.broadcastPeersLocked()
		}
		s.mu.Unlock()
	}

	return selfID, replay, peer.ch, cancel
}

func (s *TransferService) serverIPv4Addrs() []string {
	s.serverIPOnce.Do(func() {
		if s.serverIPResolver == nil {
			return
		}
		s.serverIPs = append([]string(nil), s.serverIPResolver()...)
	})
	return append([]string(nil), s.serverIPs...)
}

// Rename updates a connected device's display name and rebroadcasts the roster.
func (s *TransferService) Rename(selfID, name string, userID int64) error {
	name = strings.TrimSpace(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	peer := s.peers[selfID]
	if peer == nil || peer.userID != userID {
		return ErrTransferForbidden
	}
	if name != "" {
		peer.name = name
	}
	s.broadcastPeersLocked()
	return nil
}

// SendText relays a text/clipboard snippet from one device to another.
func (s *TransferService) SendText(fromID, toID, text string, userID int64) error {
	if strings.TrimSpace(text) == "" {
		return ErrTransferMissingText
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	from := s.peers[fromID]
	if from == nil || from.userID != userID {
		return ErrTransferForbidden
	}
	if toID == fromID {
		return ErrTransferSelfTarget
	}
	to := s.peers[toID]
	if to == nil {
		return ErrTransferPeerNotFound
	}
	fromView := from.view()
	s.publishLocked(to, TransferEvent{
		Type: "text",
		ID:   s.nextEventID(),
		From: &fromView,
		Text: text,
		Time: s.nowString(),
	})
	return nil
}

// SaveUpload streams an uploaded file to the temp dir, records it, and notifies
// the recipient with a file-offer event. The file is stored under an
// unguessable id (never the client filename) so the storage path is safe.
func (s *TransferService) SaveUpload(fromID, toID, filename, mime string, userID int64, src io.Reader, meta TransferUploadMeta) (*TransferFile, error) {
	filename = strings.TrimSpace(filename)
	if filename == "" {
		filename = "file"
	}
	if strings.TrimSpace(mime) == "" {
		mime = "application/octet-stream"
	}
	clipboardKind := strings.TrimSpace(meta.ClipboardKind)
	switch clipboardKind {
	case "", "image":
	default:
		return nil, ErrTransferClipboardKind
	}
	if clipboardKind == "image" && !strings.HasPrefix(strings.ToLower(mime), "image/") {
		return nil, ErrTransferClipboardMime
	}

	// Validate the pairing before touching the disk.
	s.mu.Lock()
	from := s.peers[fromID]
	if from == nil || from.userID != userID {
		s.mu.Unlock()
		return nil, ErrTransferForbidden
	}
	if toID == fromID {
		s.mu.Unlock()
		return nil, ErrTransferSelfTarget
	}
	if _, ok := s.peers[toID]; !ok {
		s.mu.Unlock()
		return nil, ErrTransferPeerNotFound
	}
	fromView := from.view()
	s.mu.Unlock()

	// Stream to disk without holding the lock (a large file can take a while).
	id := randomID("file-")
	if err := os.MkdirAll(s.tmpDir, 0o755); err != nil {
		return nil, err
	}
	path := filepath.Join(s.tmpDir, id)
	dst, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return nil, err
	}
	size, copyErr := io.Copy(dst, src)
	closeErr := dst.Close()
	if copyErr != nil {
		os.Remove(path)
		return nil, copyErr
	}
	if closeErr != nil {
		os.Remove(path)
		return nil, closeErr
	}

	// Re-check the recipient (it may have disconnected mid-upload) and notify.
	s.mu.Lock()
	to := s.peers[toID]
	if to == nil {
		s.mu.Unlock()
		os.Remove(path)
		return nil, ErrTransferPeerNotFound
	}
	rec := &TransferFile{
		ID:            id,
		Name:          filename,
		Mime:          mime,
		Size:          size,
		Path:          path,
		FromID:        fromID,
		ToID:          toID,
		SenderUserID:  userID,
		ClipboardKind: clipboardKind,
		createdAt:     s.now(),
	}
	s.files[id] = rec
	s.publishLocked(to, TransferEvent{
		Type: "file-offer",
		ID:   s.nextEventID(),
		From: &fromView,
		File: &FileView{
			TransferID:    id,
			Name:          filename,
			Size:          size,
			Mime:          mime,
			BatchID:       meta.Batch.ID,
			BatchTotal:    meta.Batch.Total,
			BatchIndex:    meta.Batch.Index,
			ClipboardKind: clipboardKind,
		},
		Time: s.nowString(),
	})
	s.mu.Unlock()
	return rec, nil
}

// OpenDownload returns a staged file by its (unguessable) transfer id.
func (s *TransferService) OpenDownload(transferID string) (*TransferFile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec := s.files[transferID]
	if rec == nil {
		return nil, ErrTransferNotFound
	}
	return rec, nil
}

// DeleteFile removes a staged file (e.g. after the recipient has downloaded it).
func (s *TransferService) DeleteFile(transferID string, _ int64) error {
	s.mu.Lock()
	rec := s.files[transferID]
	if rec == nil {
		s.mu.Unlock()
		return ErrTransferNotFound
	}
	delete(s.files, transferID)
	s.mu.Unlock()
	os.Remove(rec.Path)
	return nil
}

// SweepFiles removes staged files older than the TTL. Safe to call at any time.
func (s *TransferService) SweepFiles() {
	now := s.now()
	s.mu.Lock()
	stale := make([]*TransferFile, 0)
	for id, rec := range s.files {
		if now.Sub(rec.createdAt) > s.fileTTL {
			stale = append(stale, rec)
			delete(s.files, id)
		}
	}
	s.mu.Unlock()
	for _, rec := range stale {
		os.Remove(rec.Path)
	}
}

func (s *TransferService) sweepLoop() {
	ticker := time.NewTicker(s.fileTTL / 2)
	defer ticker.Stop()
	for range ticker.C {
		s.SweepFiles()
	}
}

// publishLocked performs a non-blocking send so one stuck reader never stalls
// the hub. Caller must hold s.mu, and p must be a peer currently in the map.
func (s *TransferService) publishLocked(p *transferPeer, ev TransferEvent) {
	select {
	case p.ch <- ev:
	default:
	}
}

func (s *TransferService) broadcastPeersLocked() {
	peers := s.peersSnapshotLocked()
	for _, p := range s.peers {
		s.publishLocked(p, TransferEvent{
			Type:  "peers",
			ID:    s.nextEventID(),
			Peers: peers,
			Time:  s.nowString(),
		})
	}
}

func (s *TransferService) peersSnapshotLocked() []PeerView {
	peers := make([]*transferPeer, 0, len(s.peers))
	for _, p := range s.peers {
		peers = append(peers, p)
	}
	sort.Slice(peers, func(i, j int) bool {
		if peers[i].connectedAt.Equal(peers[j].connectedAt) {
			return peers[i].id < peers[j].id
		}
		return peers[i].connectedAt.Before(peers[j].connectedAt)
	})
	out := make([]PeerView, 0, len(peers))
	for _, p := range peers {
		out = append(out, p.view())
	}
	return out
}

func (s *TransferService) nextEventID() string {
	return fmt.Sprintf("evt-%d", atomic.AddUint64(&s.eventSeq, 1))
}

func (s *TransferService) nowString() string {
	return s.now().Format(time.RFC3339)
}

func sanitizeKind(kind string) string {
	switch kind {
	case "mobile", "tablet", "desktop":
		return kind
	default:
		return ""
	}
}

func randomID(prefix string) string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return prefix + fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return prefix + hex.EncodeToString(b[:])
}
