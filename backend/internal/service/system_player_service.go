package service

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"lsdb-go/backend/internal/repository"
)

var (
	ErrSystemPlayerNotLocal    = errors.New("system playback is only available on the server computer")
	ErrSystemPlayerUnavailable = errors.New("system player is unavailable")
	ErrInvalidSystemVideo      = errors.New("invalid system video")
)

type SystemPlayRequest struct {
	Source   string `json:"source"`
	Root     *int   `json:"root"`
	Folder   string `json:"folder"`
	Filename string `json:"filename"`
}

type SystemPlayerService struct {
	items     *repository.ItemRepository
	resources *ResourceService
	videos    *MatchedVideoService
	commands  *CommandService
	localIPs  func() []netip.Addr
}

func NewSystemPlayerService(items *repository.ItemRepository, resources *ResourceService, videos *MatchedVideoService, commands *CommandService) *SystemPlayerService {
	return &SystemPlayerService{items: items, resources: resources, videos: videos, commands: commands, localIPs: activeSystemPlayerIPs}
}

func activeSystemPlayerIPs() []netip.Addr {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var ips []netip.Addr
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			if prefix, err := netip.ParsePrefix(addr.String()); err == nil {
				ips = append(ips, prefix.Addr().Unmap().WithZone(""))
			}
		}
	}
	return ips
}

func systemPlayerIP(value string) (netip.Addr, bool) {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, "\"") {
		unquoted, err := strconv.Unquote(value)
		if err != nil {
			return netip.Addr{}, false
		}
		value = unquoted
	}
	address := value
	if strings.HasPrefix(value, "[") && strings.HasSuffix(value, "]") {
		address = value[1 : len(value)-1]
	}
	ip, err := netip.ParseAddr(address)
	if err != nil {
		host, _, hostErr := net.SplitHostPort(value)
		if hostErr != nil {
			return netip.Addr{}, false
		}
		ip, err = netip.ParseAddr(host)
	}
	return ip.Unmap().WithZone(""), err == nil
}

// Forwarded addresses can only restrict an already-local socket connection.
// This avoids trusting Gin's default proxy headers to grant native execution.
func localSystemPlayerRequest(request *http.Request, ips []netip.Addr) bool {
	isLocal := func(value string) bool {
		ip, valid := systemPlayerIP(value)
		if !valid {
			return false
		}
		if ip.IsLoopback() {
			return true
		}
		for _, local := range ips {
			if ip == local.Unmap().WithZone("") {
				return true
			}
		}
		return false
	}
	if !isLocal(request.RemoteAddr) {
		return false
	}
	for _, name := range []string{"X-Forwarded-For", "X-Real-IP"} {
		for _, header := range request.Header.Values(name) {
			for _, value := range strings.Split(header, ",") {
				if !isLocal(value) {
					return false
				}
			}
		}
	}
	for _, header := range request.Header.Values("Forwarded") {
		for _, hop := range strings.Split(header, ",") {
			found := false
			for _, part := range strings.Split(hop, ";") {
				name, value, ok := strings.Cut(strings.TrimSpace(part), "=")
				if ok && strings.EqualFold(name, "for") {
					found = true
					if !isLocal(value) {
						return false
					}
				}
			}
			if !found {
				return false
			}
		}
	}
	return true
}

func (s *SystemPlayerService) isLocal(request *http.Request) bool {
	return localSystemPlayerRequest(request, s.localIPs())
}

func (s *SystemPlayerService) Available(request *http.Request) bool {
	return s.isLocal(request) && s.commands.systemPlayerSupported()
}

func (s *SystemPlayerService) Play(request *http.Request, itemID, userID int64, input SystemPlayRequest) error {
	if !s.isLocal(request) {
		return ErrSystemPlayerNotLocal
	}
	if !s.commands.systemPlayerSupported() {
		return ErrSystemPlayerUnavailable
	}
	if itemID <= 0 {
		return ErrInvalidSystemVideo
	}
	item, err := s.items.Get(strconv.FormatInt(itemID, 10), userID)
	if err != nil {
		return err
	}
	var path string
	switch input.Source {
	case "matched":
		if input.Root == nil {
			return ErrInvalidSystemVideo
		}
		path, err = s.videos.Resolve(itemID, *input.Root, input.Folder, input.Filename)
	case "trailer":
		if item.Trailer == nil || strings.TrimSpace(*item.Trailer) == "" {
			return os.ErrNotExist
		}
		if !safeVideoRelativePath(*item.Trailer) || mediaFileType(*item.Trailer) != "video" {
			return ErrInvalidSystemVideo
		}
		path, err = s.resources.Resolve(item.Base, item.Category, item.Subcategory, item.Name, *item.Trailer)
		if err != nil {
			return ErrInvalidSystemVideo
		}
		var root string
		root, err = filepath.EvalSymlinks(s.resources.fileRoot)
		if err != nil {
			return err
		}
		root, err = filepath.Abs(root)
		if err != nil {
			return err
		}
		path, err = filepath.EvalSymlinks(path)
		if err != nil {
			return err
		}
		if !videoPathWithin(root, path) || root == path {
			return ErrInvalidSystemVideo
		}
		var info os.FileInfo
		info, err = os.Stat(path)
		if err == nil && !info.Mode().IsRegular() {
			err = os.ErrNotExist
		}
	default:
		return ErrInvalidSystemVideo
	}
	if err != nil {
		return err
	}
	if err := request.Context().Err(); err != nil {
		return err
	}
	return s.commands.playSystemVideo(path)
}
