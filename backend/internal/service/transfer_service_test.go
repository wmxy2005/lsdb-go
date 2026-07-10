package service

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestTransferConnectWelcomeIncludesServerIPs(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	svc := NewTransferServiceWithDeps(t.TempDir(), func() time.Time { return now }, time.Minute)

	calls := 0
	svc.serverIPResolver = func() []string {
		calls++
		return []string{"192.168.10.87", "10.0.0.5"}
	}

	_, replay, _, cancel := svc.Connect("device-1", "Laptop", "desktop", 1, "alice")
	defer cancel()

	if calls != 1 {
		t.Fatalf("server IP resolver calls = %d, want 1", calls)
	}
	if len(replay) != 1 || replay[0].Type != "welcome" {
		t.Fatalf("welcome replay = %#v", replay)
	}
	want := []string{"192.168.10.87", "10.0.0.5"}
	if !reflect.DeepEqual(replay[0].ServerIPs, want) {
		t.Fatalf("welcome server IPs = %#v, want %#v", replay[0].ServerIPs, want)
	}

	replay[0].ServerIPs[0] = "mutated"
	_, replay, _, cancel2 := svc.Connect("device-2", "Phone", "mobile", 1, "alice")
	defer cancel2()
	if calls != 1 {
		t.Fatalf("server IP resolver calls after second connect = %d, want 1", calls)
	}
	if !reflect.DeepEqual(replay[0].ServerIPs, want) {
		t.Fatalf("second welcome server IPs = %#v, want %#v", replay[0].ServerIPs, want)
	}
}

func TestTransferConnectReplacesSameDeviceID(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	svc := NewTransferServiceWithDeps(t.TempDir(), func() time.Time { return now }, time.Minute)

	firstID, _, firstCh, firstCancel := svc.Connect("device-1", "Laptop", "desktop", 1, "alice")
	defer firstCancel()
	secondID, _, _, secondCancel := svc.Connect("device-1", "Laptop", "desktop", 1, "alice")
	defer secondCancel()

	if firstID == secondID {
		t.Fatalf("second connection reused connection id %q", secondID)
	}

	deadline := time.After(time.Second)
	for {
		select {
		case _, ok := <-firstCh:
			if !ok {
				goto closed
			}
		case <-deadline:
			t.Fatal("first connection channel was not closed")
		}
	}

closed:
	svc.mu.Lock()
	defer svc.mu.Unlock()
	if got := len(svc.peers); got != 1 {
		t.Fatalf("peer count = %d, want 1", got)
	}
	if svc.peers[secondID] == nil {
		t.Fatalf("second connection %q was not retained", secondID)
	}
}

func TestTransferClipboardImageOfferIncludesKind(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	svc := NewTransferServiceWithDeps(t.TempDir(), func() time.Time { return now }, time.Minute)

	fromID, _, _, cancelFrom := svc.Connect("sender", "Laptop", "desktop", 1, "alice")
	defer cancelFrom()
	toID, _, toCh, cancelTo := svc.Connect("receiver", "Phone", "mobile", 1, "alice")
	defer cancelTo()

	_, err := svc.SaveUpload(
		fromID,
		toID,
		"clipboard.png",
		"image/png",
		1,
		strings.NewReader("png"),
		TransferUploadMeta{ClipboardKind: "image"},
	)
	if err != nil {
		t.Fatalf("SaveUpload error = %v", err)
	}

	deadline := time.After(time.Second)
	for {
		select {
		case event := <-toCh:
			if event.Type != "file-offer" {
				continue
			}
			if event.File == nil {
				t.Fatal("file-offer missing file")
			}
			if event.File.ClipboardKind != "image" {
				t.Fatalf("clipboard kind = %q, want image", event.File.ClipboardKind)
			}
			return
		case <-deadline:
			t.Fatal("timed out waiting for file-offer")
		}
	}
}

func TestTransferClipboardImageRejectsNonImageMime(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	svc := NewTransferServiceWithDeps(t.TempDir(), func() time.Time { return now }, time.Minute)

	fromID, _, _, cancelFrom := svc.Connect("sender", "Laptop", "desktop", 1, "alice")
	defer cancelFrom()
	toID, _, _, cancelTo := svc.Connect("receiver", "Phone", "mobile", 1, "alice")
	defer cancelTo()

	_, err := svc.SaveUpload(
		fromID,
		toID,
		"clipboard.txt",
		"text/plain",
		1,
		strings.NewReader("not an image"),
		TransferUploadMeta{ClipboardKind: "image"},
	)
	if !errors.Is(err, ErrTransferClipboardMime) {
		t.Fatalf("SaveUpload error = %v, want %v", err, ErrTransferClipboardMime)
	}
}
