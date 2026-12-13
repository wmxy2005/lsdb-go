package service

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"testing"

	"gorm.io/gorm"
	"lsdb-go/backend/internal/model"
	"lsdb-go/backend/internal/repository"
)

func TestSystemPlayerLocalClient(t *testing.T) {
	ips := []netip.Addr{netip.MustParseAddr("192.168.1.20"), netip.MustParseAddr("fd00::20")}
	for _, test := range []struct {
		name, remote, forwarded, realIP, standard string
		allowed                                   bool
	}{
		{"loopback", "127.0.0.1:1234", "", "", "", true},
		{"ipv6 loopback", "[::1]:1234", "", "", "", true},
		{"mapped loopback", "[::ffff:127.0.0.1]:1234", "", "", "", true},
		{"server address", "192.168.1.20:1234", "", "", "", true},
		{"server ipv6", "[fd00::20]:1234", "", "", "", true},
		{"other LAN client", "192.168.1.21:1234", "", "", "", false},
		{"spoofed remote client", "192.168.1.21:1234", "127.0.0.1", "127.0.0.1", "", false},
		{"local proxy local client", "127.0.0.1:1234", "192.168.1.20, 127.0.0.1", "192.168.1.20", "", true},
		{"local proxy remote client", "127.0.0.1:1234", "192.168.1.21, 127.0.0.1", "", "", false},
		{"invalid forwarded value", "127.0.0.1:1234", "unknown", "", "", false},
		{"unbalanced forwarded address", "127.0.0.1:1234", "127.0.0.1]", "", "", false},
		{"real IP restricts", "127.0.0.1:1234", "127.0.0.1", "192.168.1.21", "", false},
		{"standard local forwarded", "127.0.0.1:1234", "", "", `for="[fd00::20]:4567";proto=http`, true},
		{"standard remote forwarded", "127.0.0.1:1234", "", "", "for=192.168.1.21", false},
		{"standard without IP", "127.0.0.1:1234", "", "", "proto=http", false},
		{"invalid socket address", "invalid", "127.0.0.1", "", "", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = test.remote
			if test.forwarded != "" {
				req.Header.Set("X-Forwarded-For", test.forwarded)
			}
			if test.realIP != "" {
				req.Header.Set("X-Real-IP", test.realIP)
			}
			if test.standard != "" {
				req.Header.Set("Forwarded", test.standard)
			}
			if got := localSystemPlayerRequest(req, ips); got != test.allowed {
				t.Fatalf("local=%v want %v", got, test.allowed)
			}
		})
	}
}

func newSystemPlayerTestService(t *testing.T) (*SystemPlayerService, *gorm.DB, *repository.SettingRepository, *fakeCommandRunner, string, string) {
	t.Helper()
	videos, db, settings := newMatchedVideoTestService(t)
	if err := db.AutoMigrate(&model.Itemfavi{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`UPDATE items SET base='video',category='example',name='sample',trailer='clip.mp4' WHERE id=1`).Error; err != nil {
		t.Fatal(err)
	}
	scripts, resources := t.TempDir(), t.TempDir()
	writeOSScripts(t, scripts, "windows", "playvideo")
	runner := &fakeCommandRunner{}
	commands := NewCommandServiceWithRunner(resources, scripts, "windows", runner)
	items := repository.NewItemRepository(db)
	svc := NewSystemPlayerService(items, NewResourceService(resources), videos, commands)
	svc.localIPs = func() []netip.Addr { return []netip.Addr{netip.MustParseAddr("192.168.1.20")} }
	return svc, db, settings, runner, resources, scripts
}

func TestSystemPlayerResolvesFilesAndRechecksLocalClient(t *testing.T) {
	svc, db, settings, runner, resources, scripts := newSystemPlayerTestService(t)
	rootA, rootB := t.TempDir(), t.TempDir()
	folder, filename := "关联 #+", "sub/video ' $name &.. #+.MP4"
	for _, root := range []string{rootA, rootB} {
		writeMatchedTestFile(t, root, folder+"/"+filename)
	}
	if err := db.Exec(`CREATE TABLE items_match(item_id INTEGER,folder TEXT)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO items_match VALUES (1,?)`, folder).Error; err != nil {
		t.Fatal(err)
	}
	setMatchedTestRoots(t, settings, rootA, rootB)
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	if !svc.Available(req) {
		t.Fatal("local player should be available")
	}
	index := 1
	input := SystemPlayRequest{Source: "matched", Root: &index, Folder: folder, Filename: filename}
	if err := svc.Play(req, 1, 0, input); err != nil {
		t.Fatal(err)
	}
	expected, err := filepath.EvalSymlinks(filepath.Join(rootB, folder, filename))
	if err != nil {
		t.Fatal(err)
	}
	assertCommandCall(t, runner, "powershell", powershellUTF8Args(filepath.Join(scripts, "windows", "playvideo.ps1"), "-Path", expected))
	runner.calls = nil
	req.RemoteAddr = "192.168.1.21:1234"
	req.Header.Set("X-Forwarded-For", "127.0.0.1")
	if err := svc.Play(req, 1, 0, input); !errors.Is(err, ErrSystemPlayerNotLocal) {
		t.Fatalf("remote play accepted: %v", err)
	}
	assertNoCommandCalls(t, runner)
	req.RemoteAddr = "127.0.0.1:1234"
	req.Header.Del("X-Forwarded-For")
	trailer := writeMatchedTestFile(t, resources, "video/example/sample/clip.mp4")
	if err := svc.Play(req, 1, 0, SystemPlayRequest{Source: "trailer", Filename: "../ignored.mp4"}); err != nil {
		t.Fatal(err)
	}
	assertCommandCall(t, runner, "powershell", powershellUTF8Args(filepath.Join(scripts, "windows", "playvideo.ps1"), "-Path", trailer))
	runner.calls = nil
	for _, bad := range []SystemPlayRequest{
		{Source: "matched", Folder: folder, Filename: filename},
		{Source: "matched", Root: &index, Folder: "../outside", Filename: filename},
		{Source: "matched", Root: &index, Folder: folder, Filename: "../outside.mp4"},
		{Source: "matched", Root: &index, Folder: folder, Filename: "missing.mp4"},
		{Source: "matched", Root: &index, Folder: "unrelated", Filename: filename},
		{Source: "other"},
	} {
		if err := svc.Play(req, 1, 0, bad); err == nil {
			t.Fatalf("invalid input accepted: %#v", bad)
		}
		assertNoCommandCalls(t, runner)
	}
	if err := db.Exec(`UPDATE items SET trailer='https://example.com/video.mp4' WHERE id=1`).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.Play(req, 1, 0, SystemPlayRequest{Source: "trailer"}); !errors.Is(err, ErrInvalidSystemVideo) {
		t.Fatalf("external trailer accepted: %v", err)
	}
	assertNoCommandCalls(t, runner)
	if err := db.Exec(`UPDATE items SET trailer='clip.mp4' WHERE id=1`).Error; err != nil {
		t.Fatal(err)
	}
	runner.err = errors.New("opener failed")
	if err := svc.Play(req, 1, 0, SystemPlayRequest{Source: "trailer"}); err == nil {
		t.Fatal("launcher error was lost")
	}
	runner.calls = nil
	if err := os.Remove(filepath.Join(scripts, "windows", "playvideo.ps1")); err != nil {
		t.Fatal(err)
	}
	if svc.Available(req) {
		t.Fatal("missing script should disable playback")
	}
	if err := svc.Play(req, 1, 0, input); !errors.Is(err, ErrSystemPlayerUnavailable) {
		t.Fatalf("missing launcher accepted: %v", err)
	}
	assertNoCommandCalls(t, runner)
}

func TestSystemPlaybackCannotUseGenericCommandEndpoint(t *testing.T) {
	svc, _, _, runner, _, _ := newSystemPlayerTestService(t)
	if err := svc.commands.Run("playvideo", "video.mp4"); !errors.Is(err, ErrUnsupportedCommand) {
		t.Fatalf("generic command accepted: %v", err)
	}
	if err := svc.commands.ValidateInvocation("playvideo", "", SyncArgs{Extra: []ExtraArg{{Name: "Path", Value: "video.mp4"}}}); !errors.Is(err, ErrUnsupportedCommand) {
		t.Fatalf("scheduled playback accepted: %v", err)
	}
	assertNoCommandCalls(t, runner)
}

func TestSystemPlayerRejectsEscapingTrailerSymlink(t *testing.T) {
	svc, _, _, runner, resources, _ := newSystemPlayerTestService(t)
	outside := writeMatchedTestFile(t, t.TempDir(), "outside.mp4")
	directory := filepath.Join(resources, "video", "example", "sample")
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(directory, "clip.mp4")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	if err := svc.Play(req, 1, 0, SystemPlayRequest{Source: "trailer"}); !errors.Is(err, ErrInvalidSystemVideo) {
		t.Fatalf("escaping trailer accepted: %v", err)
	}
	assertNoCommandCalls(t, runner)
}
