package app

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRecycledSelection(t *testing.T) {
	for _, kind := range []string{"RESTORE", "CLEAR_RECYCLE"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			created := make(chan string, 2)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/batch/createBatchTask.action":
					if r.FormValue("type") != kind || r.FormValue("familyId") != "" {
						t.Error("scope")
					}
					created <- r.FormValue("taskInfos")
					io.WriteString(w, `{"res_code":0,"taskId":"1"}`)
				case "/batch/checkBatchTask.action":
					io.WriteString(w, `{"res_code":0,"taskStatus":4,"subTaskCount":1,"successedCount":1}`)
				default:
					t.Error("unexpected action")
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			c := newTestFamilyAPI(t, server.URL).base
			const records = `{"res_code":0,"count":3,"fileList":[{"id":35,"name":"file","isFolder":0},{"id":36,"name":"unknown"}],"folderList":[{"id":9007199254740995,"name":"folder","pathStr":"/original"}]}`
			data := records
			c.web = fakePortal(t, func(r *http.Request) string {
				if r.URL.Query().Get("family") != "false" || r.URL.Query().Get("pageNum") != "1" {
					t.Fatal("wrong scope")
				}
				return data
			})
			bin, err := c.Recycle(ctx, 1)
			if err != nil || len(bin.Items) != 3 || !bin.Items[0].Dir || bin.Items[2].Known {
				t.Fatal(err)
			}
			purge := kind == "CLEAR_RECYCLE"
			if c.ChangeRecycled(ctx, bin, "36", purge) == nil {
				t.Fatal("unknown type")
			}
			data = strings.ReplaceAll(records, "/original", "/moved")
			if c.ChangeRecycled(ctx, bin, bin.Items[0].ID, purge) == nil || len(created) != 0 {
				t.Fatal("changed item submitted")
			}
			data = records
			if err := c.ChangeRecycled(ctx, bin, bin.Items[0].ID, purge); err != nil {
				t.Fatal(err)
			}
			if len(created) != 1 || <-created != `[{"fileId":"9007199254740995","fileName":"folder","isFolder":1}]` {
				t.Fatal("expected only selected folder")
			}
		})
	}
}
