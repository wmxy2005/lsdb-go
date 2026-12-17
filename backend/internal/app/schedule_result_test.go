package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestScheduleResultRouteAuthentication(t *testing.T) {
	for _, skipAuth := range []bool{false, true} {
		t.Run(fmt.Sprint(skipAuth), func(t *testing.T) {
			tmp := t.TempDir()
			t.Setenv("LSDB_DB_PATH", filepath.Join(tmp, "schedule.db"))
			t.Setenv("LSDB_FILE_ROOT", filepath.Join(tmp, "files"))
			t.Setenv("LSDB_JWT_SECRET", "test-secret")
			t.Setenv("LSDB_CMD_SKIP_AUTH", fmt.Sprint(skipAuth))
			setCommandScriptDir(t)
			srv, err := New()
			if err != nil {
				t.Fatal(err)
			}
			sqlDB, _ := srv.DB.DB()
			defer sqlDB.Close()
			request := func(method, path, body, token string) *httptest.ResponseRecorder {
				req := httptest.NewRequest(method, path, strings.NewReader(body))
				if body != "" {
					req.Header.Set("Content-Type", "application/json")
				}
				if token != "" {
					req.Header.Set("Authorization", "Bearer "+token)
				}
				w := httptest.NewRecorder()
				srv.Router.ServeHTTP(w, req)
				return w
			}
			if !skipAuth {
				if w := request("GET", "/api/cmd/schedules/1/result", "", ""); w.Code != http.StatusUnauthorized {
					t.Fatalf("unauthorized result: %d %s", w.Code, w.Body)
				}
			}
			token := ""
			if !skipAuth {
				token = registerAndLogin(t, srv)
			}
			body := fmt.Sprintf(`{"name":"sync","kind":"once","runAt":%q,"base":"b","item":"i"}`, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
			if w := request("POST", "/api/cmd/schedules", body, token); w.Code != 200 {
				t.Fatalf("create: %d %s", w.Code, w.Body)
			}
			if w := request("GET", "/api/cmd/schedules/1/result", "", token); w.Code != 200 || !strings.Contains(w.Body.String(), `"data":null`) {
				t.Fatalf("result: %d %s", w.Code, w.Body)
			}
			if w := request("GET", "/api/cmd/schedules", "", token); w.Code != 200 || !strings.Contains(w.Body.String(), `"running":false`) {
				t.Fatalf("list: %d %s", w.Code, w.Body)
			}
			if w := request("PUT", "/api/cmd/schedules/1", `{"name":"sync","kind":"startup","base":"b","item":"i"}`, token); w.Code != 200 || !strings.Contains(w.Body.String(), `"kind":"startup"`) || !strings.Contains(w.Body.String(), `"runAt":""`) {
				t.Fatalf("startup update: %d %s", w.Code, w.Body)
			}
			if w := request("GET", "/api/cmd/schedules/1/result", "", token); w.Code != 200 || !strings.Contains(w.Body.String(), `"data":null`) {
				t.Fatalf("editing unexpectedly ran startup task: %d %s", w.Code, w.Body)
			}
			if w := request("DELETE", "/api/cmd/schedules/1", "", token); w.Code != 200 {
				t.Fatalf("delete: %d %s", w.Code, w.Body)
			}
		})
	}
}
