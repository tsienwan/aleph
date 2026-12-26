package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

// registerLedger 只挂在已登录、写入同源的接口下。配对设备通过独立的受限登录提交截屏文字，无法访问这些路由。
func registerLedger(o Options, api *http.ServeMux) {
	s := o.Store
	api.HandleFunc("GET /api/v1/settings/shortcuts", func(w http.ResponseWriter, r *http.Request) {
		items, err := s.Shortcuts()
		if err != nil {
			ledgerResult(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	})
	api.HandleFunc("PUT /api/v1/settings/shortcuts", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID          string  `json:"id"`
			Agent       *string `json:"agent"`
			Link        *string `json:"link"`
			OnlyIfEmpty bool    `json:"only_if_empty"`
		}
		if readLedgerJSON(w, r, &in) {
			ledgerResult(w, s.UpdateShortcut(in.ID, in.Agent, in.Link, in.OnlyIfEmpty, time.Now()))
		}
	})
	api.HandleFunc("GET /api/v1/ledger", func(w http.ResponseWriter, r *http.Request) {
		data, err := s.ViewLedger(time.Now())
		if err != nil {
			ledgerResult(w, err)
			return
		}
		writeJSON(w, http.StatusOK, data)
	})
	api.HandleFunc("POST /api/v1/ledger", func(w http.ResponseWriter, r *http.Request) {
		// 兼容旧页面重试：只有省略 type 才按支出处理，显式 null 或空串要拒绝。
		var in struct {
			store.LedgerEntry
			Direction *string `json:"type"`
		}
		in.Direction = new("expense")
		if !readLedgerJSON(w, r, &in) {
			return
		}
		if in.Direction == nil {
			ledgerResult(w, store.ErrLedgerInvalid)
			return
		}
		in.Type = *in.Direction
		ledgerResult(w, s.AddLedgerEntry(in.LedgerEntry, time.Now()))
	})
	api.HandleFunc("DELETE /api/v1/ledger/{id}", func(w http.ResponseWriter, r *http.Request) {
		ledgerResult(w, s.DeleteLedgerEntry(r.PathValue("id"), time.Now()))
	})
	api.HandleFunc("PUT /api/v1/ledger/prefs", func(w http.ResponseWriter, r *http.Request) {
		var in store.LedgerPrefs
		if readLedgerJSON(w, r, &in) {
			ledgerResult(w, s.SetLedgerPrefs(in, time.Now()))
		}
	})
	o.loop(func(ctx context.Context) {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		failed := false
		for {
			err := s.RefreshLedger(time.Now())
			if err != nil && !failed {
				log.Print("暂时无法更新账本统计，请检查存储空间和加密密钥。")
			}
			failed = err != nil
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	})
}

func readLedgerJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(v) != nil || dec.Decode(new(any)) != io.EOF {
		writeErr(w, http.StatusBadRequest, "bad_request", "请求内容不是合法的 JSON。")
		return false
	}
	return true
}

func ledgerResult(w http.ResponseWriter, err error) {
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	case errors.Is(err, store.ErrLedgerInvalid):
		writeErr(w, http.StatusBadRequest, "ledger_invalid", store.ErrLedgerInvalid.Error())
	case errors.Is(err, store.ErrLedgerConflict):
		writeErr(w, http.StatusConflict, "ledger_conflict", store.ErrLedgerConflict.Error())
	case errors.Is(err, store.ErrLedgerFull):
		writeErr(w, http.StatusConflict, "ledger_full", store.ErrLedgerFull.Error())
	default:
		writeErr(w, http.StatusInternalServerError, "ledger_unavailable", "暂时无法读写账本，请检查存储空间和加密密钥。")
	}
}
