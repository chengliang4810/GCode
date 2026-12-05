package remote

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"gcode/internal/contracts"
)

// stateHandlers serves the on-demand half of lazy hydration:
//
//	GET /v1/state/{domain}[?sessionId=…]
//	→ 200 {"domain":"sessions","revision":903,"sequence":118,"value":…}
//
// The value is the section exactly as a patch frame would carry it, read from the
// same snapshot the caller's subscription is built from, so "shell + per-domain"
// reconstructs the full snapshot byte for byte instead of a lookalike. An
// unknown domain is a 400 with the accept list; this route never uses 404 to mean
// "no such domain", because 404 belongs to "no such route".
//
// The messages domain also answers a page instead of its whole value when the
// caller states a limit:
//
//	GET /v1/state/messages?sessionId=s_7&limit=40[&after=m_500]
//	→ 200 {"sessionId":"s_7","revision":902,"sequence":118,
//	      "messages":[40 条],"total":512,"after":"m_500","nextAfter":"m_540","hasMore":true}
//
// Paging exists because the shell snapshot carries only the newest tail of each
// conversation (§10.3). A page is a distinct shape on purpose: writing it into a
// mirror as the whole `messages` domain would delete history the client already
// held.
func (s Server) stateHandlers(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/state/{domain}", func(w http.ResponseWriter, r *http.Request) {
		// The domain check comes first: an unknown name is a client bug, and a
		// client bug must not pull a whole snapshot out of the core.
		domain := contracts.PatchDomain(r.PathValue("domain"))
		if !contracts.KnownDomain(domain) {
			writeProtocolErrorBody(w, http.StatusBadRequest, DomainError{
				Error:   "unknown-domain",
				Accept:  contracts.DomainNames(),
				Message: "该宿主没有这个域，请按 accept 列表重取",
			})
			return
		}
		if domain == contracts.DomainMessages {
			if r.URL.Query().Has("limit") {
				s.messagePage(w, r)
				return
			}
			if r.URL.Query().Has("after") {
				// An anchor without a page size is a request this host cannot
				// interpret: "after" only means "the next page from here".
				writeProtocolError(w, http.StatusBadRequest, ProtocolError{
					Error:   "invalid-request",
					Message: "分页读取需要 limit；after 只是续接锚点",
				})
				return
			}
		}
		// The scope is the subscriber's own view of the session set: the same
		// query syntax /v1/snapshot and /v1/events take, applied by the same
		// core projection. A domain read under a scope therefore holds what a
		// subscriber scoped that way already holds, and never more.
		sessionIDs, err := sessionScopeFromRequest(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		// The sequence is read before the value it describes. A value read
		// afterwards can only be at the same or a newer revision, so the pair
		// never states a sequence the value does not cover yet.
		status, ok := s.hostStatus(w, r)
		if !ok {
			return
		}
		snapshot, err := s.Core.Snapshot(r.Context(), sessionIDs...)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		remoteSnapshot(&snapshot)
		s.terminalProjection(r, &snapshot)
		value, encoded := contracts.DomainValue(snapshot, domain)
		if !encoded {
			// The domain was known a moment ago, so the only way here is an
			// unencodable section: refuse instead of answering a null value.
			http.Error(w, "state domain cannot be encoded", http.StatusInternalServerError)
			return
		}
		writeJSON(w, contracts.DomainValueReply{
			Domain:   string(domain),
			Revision: snapshot.Revision,
			Sequence: status.Sequence,
			Value:    value,
		})
	})
}

// messagePage answers one page of a conversation's transcript. The scope is
// exactly one session: paging two conversations at once would make the anchor
// ambiguous, and the client pages the transcript it is showing.
func (s Server) messagePage(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	sessionIDs, err := sessionScopeFromRequest(r)
	if err != nil {
		writeProtocolError(w, http.StatusBadRequest, ProtocolError{
			Error:   "invalid-request",
			Message: err.Error(),
		})
		return
	}
	if len(sessionIDs) != 1 {
		writeProtocolError(w, http.StatusBadRequest, ProtocolError{
			Error:   "invalid-request",
			Message: "分页读取需要恰好一个 sessionId",
		})
		return
	}
	limit, err := strconv.Atoi(strings.TrimSpace(query.Get("limit")))
	if err != nil || limit < 1 || limit > contracts.MessagePageLimit {
		writeProtocolError(w, http.StatusBadRequest, ProtocolError{
			Error:   "invalid-request",
			Message: "limit 必须是 1…" + strconv.Itoa(contracts.MessagePageLimit) + " 的整数",
		})
		return
	}
	anchors := query["after"]
	if len(anchors) > 1 {
		writeProtocolError(w, http.StatusBadRequest, ProtocolError{
			Error:   "invalid-request",
			Message: "after 只能给一个锚点",
		})
		return
	}
	after := ""
	if len(anchors) == 1 {
		after = strings.TrimSpace(anchors[0])
	}
	status, ok := s.hostStatus(w, r)
	if !ok {
		return
	}
	// The page is read under the same projection as everything else, and under
	// this one session's scope, so it cannot carry another conversation's body.
	snapshot, err := s.Core.Snapshot(r.Context(), sessionIDs[0])
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	page, err := contracts.MessagePageOf(snapshot.Messages[sessionIDs[0]], after, limit)
	if err != nil {
		if errors.Is(err, contracts.ErrMessageAnchor) {
			writeProtocolError(w, http.StatusBadRequest, ProtocolError{
				Error:   "message-anchor-unknown",
				Message: "分页锚点不在该会话的正文里，请从头重取",
			})
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	page.SessionID = sessionIDs[0]
	page.Revision = snapshot.Revision
	page.Sequence = status.Sequence
	writeJSON(w, page)
}

// shellRequested reads the optional `shell=1` selector of GET /v1/snapshot. The
// flag is a representation choice, not a new route, so the route table does not
// grow a second entry. Any other value is refused instead of guessed: a client
// that meant "shell" must never receive a full snapshot by accident.
func shellRequested(r *http.Request) (shell bool, ok bool) {
	values, present := r.URL.Query()["shell"]
	if !present {
		return false, true
	}
	if len(values) != 1 || values[0] != "1" {
		return false, false
	}
	return true, true
}

// shellTailSessions is how many conversations the first screen carries the tail
// of. The core's session order is the sidebar order, so these are the rows the
// user sees without scrolling; a conversation further down is hydrated by paging
// when it is opened. The cap also bounds what one shell read costs the host: the
// scope projection clones message bodies, and "all sessions, all history" is the
// cost this whole milestone exists to remove.
const shellTailSessions = 12

// shellSnapshot answers the first screen: conversations, groups and the newest
// transcript tails, trimmed to the shell budget. Everything else stays fetchable
// per domain, so the answer is small without pretending the omitted state does
// not exist.
func (s Server) shellSnapshot(w http.ResponseWriter, r *http.Request, snapshot contracts.Snapshot, sessionIDs []string) {
	// An empty selection is a global summary and carries no message bodies at all
	// (contracts.SessionProjection), so the shell asks for the conversations it
	// shows a tail of instead of reusing the summary it was handed.
	if len(sessionIDs) == 0 {
		sessionIDs = shellTailScope(snapshot.Sessions)
	}
	if len(sessionIDs) > 0 {
		detail, err := s.Core.Snapshot(r.Context(), sessionIDs...)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		remoteSnapshot(&detail)
		snapshot = detail
	}
	status, ok := s.hostStatus(w, r)
	if !ok {
		return
	}
	shell, err := contracts.ShellOf(snapshot, contracts.ShellTailMessages, status.Sequence)
	if err != nil {
		if errors.Is(err, contracts.ErrShellOverBudget) {
			// The conversation list alone does not fit: refusing honestly beats
			// answering a body the client asked to be small.
			writeProtocolError(w, http.StatusInternalServerError, ProtocolError{
				Error:   "shell-over-budget",
				Message: "会话外壳本身超出预算，请改用完整快照",
			})
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, shell)
}

// shellTailScope names the conversations whose tail the first screen carries:
// the first shellTailSessions top-level sessions, in the core's own order. Forks,
// side chats and subagent tasks belong to another session's screen, so they do
// not take a tail slot.
func shellTailScope(sessions []contracts.Session) []string {
	ids := make([]string, 0, shellTailSessions)
	for _, session := range sessions {
		if !session.TopLevel() {
			continue
		}
		ids = append(ids, session.ID)
		if len(ids) == shellTailSessions {
			break
		}
	}
	return ids
}

// hostStatus reads the engine counters a read answer states. The counters are
// read before the state they describe, so a value never claims a sequence it does
// not cover yet. A failing counter read is a 500 because the answer without them
// would be a guess.
func (s Server) hostStatus(w http.ResponseWriter, r *http.Request) (contracts.HostStatus, bool) {
	service, ok := s.Core.(contracts.HostStatusService)
	if !ok {
		return contracts.HostStatus{}, true
	}
	status, err := service.HostStatus(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return contracts.HostStatus{}, false
	}
	return status, true
}

// writeProtocolErrorBody lives in protocol.go: both refusals share one body
// writer, so an unknown domain and a stale protocol version cannot disagree
// about caching rules.
