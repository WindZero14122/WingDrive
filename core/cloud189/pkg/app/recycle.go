package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"

	"github.com/gowsp/cloud189/pkg/drive"
)

var ErrRecycle = errors.New("recycle list unavailable")

type Recycled struct {
	ID, Name, Path, Modified string
	Size                     int64
	Dir, Known               bool
}
type RecyclePage struct {
	Page, Total int
	More        bool
	Items       []Recycled
}

type recycleEntry struct {
	ID                             json.Number
	Name, PathStr, LastOpTime, MD5 string
	Size                           int64
	IsFolder                       json.RawMessage
}

func (c *Client) Recycle(ctx context.Context, page int) (RecyclePage, error) {
	if !c.HasPortal() {
		return RecyclePage{}, ErrPortal
	}
	if page < 1 || page > 100000 {
		return RecyclePage{}, ErrRecycle
	}
	const size = 60
	var data struct {
		Count                *int
		FileList, FolderList []recycleEntry
	}
	params := url.Values{"pageNum": {strconv.Itoa(page)}, "pageSize": {strconv.Itoa(size)}, "iconOption": {"1"}, "family": {"false"}}
	err := c.web.get(ctx, "file/listRecycleBinFiles", params, &data)
	if err != nil || data.Count == nil || *data.Count < 0 {
		return RecyclePage{}, ErrRecycle
	}
	result := RecyclePage{Page: page, Total: *data.Count, More: page*size < *data.Count, Items: []Recycled{}}
	seen := map[string]bool{}
	for i, e := range append(data.FolderList, data.FileList...) {
		id := e.ID.String()
		if !cloudID.MatchString(id) || seen[id] || e.Name == "" || strings.ContainsAny(e.Name, "\r\n\x00") {
			return RecyclePage{}, ErrRecycle
		}
		seen[id] = true
		item := Recycled{ID: id, Name: e.Name, Path: e.PathStr, Modified: e.LastOpTime, Size: e.Size}
		flag := strings.Trim(string(e.IsFolder), `"`)
		switch {
		case i < len(data.FolderList) || flag == "true" || flag == "1":
			item.Known = true
			item.Dir = true
		case flag == "false" || flag == "0" || len(e.MD5) == 32:
			item.Known = true
		}
		result.Items = append(result.Items, item)
	}
	if len(result.Items) > size || len(result.Items) > result.Total || len(result.Items) == 0 && (page-1)*size < result.Total {
		return RecyclePage{}, ErrRecycle
	}
	return result, nil
}

// Only submit one verified record; there is deliberately no empty-bin operation.
func (c *Client) ChangeRecycled(ctx context.Context, previous RecyclePage, id string, purge bool) error {
	var chosen Recycled
	for _, item := range previous.Items {
		if item.ID == id && item.Known {
			chosen = item
			break
		}
	}
	if chosen.ID == "" {
		return drive.ErrChanged
	}
	latest, err := c.Recycle(ctx, previous.Page)
	if err != nil {
		return err
	}
	for _, item := range latest.Items {
		if item != chosen {
			continue
		}
		task := batchTaskInfo{FileID: item.ID, FileName: item.Name}
		if item.Dir {
			task.IsFolder = 1
		}
		payload, err := json.Marshal([]batchTaskInfo{task})
		if err != nil {
			return err
		}
		kind := "RESTORE"
		if purge {
			kind = "CLEAR_RECYCLE"
		}
		batch := c.personalBatch()
		key, err := batch.create(ctx, kind, url.Values{"type": {kind}, "taskInfos": {string(payload)}})
		if err != nil {
			return err
		}
		return batch.wait(ctx, kind, key)
	}
	return drive.ErrChanged
}
