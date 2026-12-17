package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"qrtrail/internal/events"
	"qrtrail/internal/ids"
	"qrtrail/internal/store"
	"qrtrail/internal/urlpolicy"
)

// handleRedirect is the permanent public route encoded into every QR code.
// It resolves the immutable public ID to the current effective destination
// and answers with a 302. The request's query string is ignored entirely, so
// it can never select the target.
func (s *Server) handleRedirect(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store, max-age=0")
	h.Set("X-Robots-Tag", "noindex, nofollow")

	publicID := r.PathValue("id")
	if !ids.ValidPublicID(publicID) {
		writePlain(w, http.StatusNotFound, "Not found.")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	res, err := s.Store.ResolveCode(ctx, publicID)
	if errors.Is(err, store.ErrNotFound) {
		// Unknown IDs are not recorded: they cannot be attributed to anything.
		writePlain(w, http.StatusNotFound, "Not found.")
		return
	}
	if err != nil {
		s.Logger.Error("resolve code", "error", err)
		writePlain(w, http.StatusServiceUnavailable, "This link is temporarily unavailable.")
		return
	}

	cls := events.Classify(r.Method, r.UserAgent())
	ev := store.RedirectEvent{
		OccurredAt:            store.Now(),
		CodeID:                res.CodeID,
		CampaignID:            res.CampaignID,
		BatchID:               res.BatchID,
		Design:                res.Design,
		DestinationRevisionID: res.RevisionID,
		Method:                r.Method,
		Classification:        cls.Class,
		DeviceCategory:        cls.Device,
		OS:                    cls.OS,
		Browser:               cls.Browser,
		ReferrerHost:          events.ReferrerHost(r.Referer()),
	}

	if res.CodeStatus != "active" || res.CampaignStatus != "active" {
		ev.Result = "inactive"
		s.Recorder.Record(ev)
		writePlain(w, http.StatusGone, "This code is no longer active.")
		return
	}

	target, err := urlpolicy.ValidateDestination(res.URL, s.Config.AllowHTTPDestinations)
	if err != nil {
		// Stored destinations are validated on write; reaching this means the
		// stored value or the policy changed. Fail closed rather than redirect.
		s.Logger.Error("stored destination fails policy", "code_id", res.CodeID, "error", err)
		ev.Result = "destination_invalid"
		s.Recorder.Record(ev)
		writePlain(w, http.StatusServiceUnavailable, "This link is temporarily unavailable.")
		return
	}

	ev.Result = "redirected"
	s.Recorder.Record(ev)
	http.Redirect(w, r, target, http.StatusFound)
}

func writePlain(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(msg + "\n"))
}
