package server

import (
	"errors"
	"net/http"
	"time"

	"github.com/tsienwan/aleph/internal/store"
)

// guard 已核对地址，gate 已核对记账会话。读取结束再检查一次，防止慢请求跨过撤销。
func (a *authn) captureBill(w http.ResponseWriter, r *http.Request, session store.Session) {
	var in store.BillInput
	if !readLedgerJSON(w, r, &in) {
		return
	}
	if !a.billSessionActive(session) {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "请重新配对记账设备。")
		return
	}
	out, err := a.o.Store.CaptureBill(session, in, time.Now())
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, out)
	case errors.Is(err, store.ErrBillSession):
		writeErr(w, http.StatusUnauthorized, "unauthorized", err.Error())
	case errors.Is(err, store.ErrBillReview):
		writeErr(w, http.StatusConflict, "bill_review", err.Error())
	case errors.Is(err, store.ErrBillAnswer):
		writeErr(w, http.StatusBadRequest, "bill_answer", err.Error())
	case errors.Is(err, store.ErrBillFrequent):
		writeErr(w, http.StatusTooManyRequests, "bill_frequent", err.Error())
	default:
		ledgerResult(w, err)
	}
}
