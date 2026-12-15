package adapters

import (
	"bufio"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/bhavikachhabra/mbison-hr-api/internal/attendance/devices"
	"github.com/bhavikachhabra/mbison-hr-api/internal/attendance/ingest"
)

type ADMSHandler struct {
	devices *devices.Service
	ingest  *ingest.Service
}

func NewADMSHandler(dev *devices.Service, ing *ingest.Service) *ADMSHandler {
	return &ADMSHandler{devices: dev, ingest: ing}
}

func (h *ADMSHandler) RegisterRoutes(r chi.Router) {
	r.Get("/iclock/cdata", h.handshake)
	r.Post("/iclock/cdata", h.receiveData)
	r.Get("/iclock/getrequest", h.getRequest)
}

func (h *ADMSHandler) handshake(w http.ResponseWriter, r *http.Request) {
	sn := strings.TrimSpace(r.URL.Query().Get("SN"))
	if sn == "" {
		http.Error(w, "missing SN", http.StatusBadRequest)
		return
	}
	dev, err := h.devices.ResolveBySerial(r.Context(), sn)
	if err != nil {
		http.Error(w, "unregistered device", http.StatusUnauthorized)
		return
	}
	h.devices.TouchLastSeen(r.Context(), dev.DeviceID, r.RemoteAddr)
	w.Header().Set("Content-Type", "text/plain")
	_, _ = fmt.Fprintf(w, "GET OPTION FROM: %s\r\nATTLOGStamp=0\r\nOPERLOGStamp=9999\r\nErrorDelay=30\r\nDelay=10\r\nRealtime=1\r\nTransTimes=00:00;14:05\r\nTransInterval=1\r\n", sn)
}

func (h *ADMSHandler) receiveData(w http.ResponseWriter, r *http.Request) {
	sn := strings.TrimSpace(r.URL.Query().Get("SN"))
	table := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("table")))
	dev, err := h.devices.ResolveBySerial(r.Context(), sn)
	if err != nil {
		http.Error(w, "unregistered device", http.StatusUnauthorized)
		return
	}
	h.devices.TouchLastSeen(r.Context(), dev.DeviceID, r.RemoteAddr)

	if table != "ATTLOG" {
		_, _ = w.Write([]byte("OK"))
		return
	}

	tz := h.ingest.LocationTimezone(r.Context(), dev.CompanyID, dev.WorkLocationID)
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.FixedZone("IST", 5*3600+1800)
	}

	accepted := 0
	scanner := bufio.NewScanner(r.Body)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		// ZKTeco / eSSL ATTLOG format: <PIN>\t<YYYY-MM-DD HH:MM:SS>\t<Status>\t<VerifyMode>...
		cols := strings.Split(line, "\t")
		if len(cols) < 2 {
			continue
		}
		pin := strings.TrimSpace(cols[0])
		ts, parseErr := time.ParseInLocation("2006-01-02 15:04:05", strings.TrimSpace(cols[1]), loc)
		if parseErr != nil {
			continue
		}
		verify := "fingerprint"
		if len(cols) >= 4 {
			switch strings.TrimSpace(cols[3]) {
			case "15":
				verify = "face"
			case "3":
				verify = "pin"
			case "4":
				verify = "card"
			}
		}
		if _, err := h.ingest.Ingest(r.Context(), ingest.PunchInput{
			CompanyID:        dev.CompanyID,
			DeviceUserCode:   pin,
			DeviceID:         &dev.DeviceID,
			WorkLocationID:   dev.WorkLocationID,
			SourceType:       "adms_push",
			VerificationMode: verify,
			EventType:        "punch",
			EventTime:        ts.UTC(),
			IPAddress:        r.RemoteAddr,
			RawPayload:       map[string]string{"line": line, "sn": sn},
		}); err == nil {
			accepted++
		}
	}
	w.Header().Set("Content-Type", "text/plain")
	_, _ = fmt.Fprintf(w, "OK: %d", accepted)
}

func (h *ADMSHandler) getRequest(w http.ResponseWriter, r *http.Request) {
	sn := strings.TrimSpace(r.URL.Query().Get("SN"))
	if dev, err := h.devices.ResolveBySerial(r.Context(), sn); err == nil {
		h.devices.TouchLastSeen(r.Context(), dev.DeviceID, r.RemoteAddr)
	}
	w.Header().Set("Content-Type", "text/plain")
	_, _ = w.Write([]byte("OK"))
}