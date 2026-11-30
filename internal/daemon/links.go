package daemon

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/doclinks"
)

// captureLinks records the docs a tool call of the agent published: Claude
// artifacts, Confluence pages and Google docs. It runs inside the hook's
// short timeout, so it only reads the payload and writes the database.
func (s *Server) captureLinks(h api.Hook) {
	tool, _ := h.Payload["tool_name"].(string)
	if tool == "" {
		return
	}
	found := doclinks.Capture(tool, h.Payload["tool_input"], h.Payload["tool_response"])
	changed, prs := false, false
	for _, f := range found {
		if repo, number, u, ok := doclinks.PullRequest(f.URL); ok {
			c, err := s.Store.LinkPR(h.Work, api.PR{Repo: repo, Number: number, URL: u})
			changed = changed || (err == nil && c)
			prs = prs || (err == nil && c)
			continue
		}
		c, err := s.Store.UpsertLink(h.Work, doclinks.Normalize(f.URL), api.Link{URL: f.URL, Title: f.Title, Kind: f.Kind, Source: api.SourceAuto})
		changed = changed || (err == nil && c)
	}
	if changed {
		s.publishWork(h.Work)
	}
	if prs {
		s.Refresh() // their state, checks and review
	}
}

// AddLink records a doc for the work by hand (the user) or through the
// agent's link_add tool. Only web addresses are taken.
func (s *Server) AddLink(id string, req api.AddLink) (api.Work, error) {
	raw := strings.TrimSpace(req.URL)
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return api.Work{}, errors.New("a link needs an http or https address")
	}
	// A pull request goes under PRs, and a Jira issue under tickets, not
	// among the docs.
	if _, _, _, ok := doclinks.PullRequest(raw); ok {
		return s.LinkPR(id, raw)
	}
	if key, ok := doclinks.JiraKey(raw); ok {
		return s.LinkTicket(id, key)
	}
	kind := strings.TrimSpace(req.Kind)
	switch kind {
	case "":
		kind = doclinks.Kind(raw)
	case api.LinkArtifact, api.LinkWiki, api.LinkDoc, api.LinkOther:
	default:
		return api.Work{}, errors.New("kind is one of artifact, wiki, doc or link")
	}
	source := req.Source
	if source != api.SourceAgent && source != api.SourceAuto {
		source = api.SourceUser
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = doclinks.Title(raw)
	}
	if _, err := s.Store.Get(id); err != nil {
		return api.Work{}, err
	}
	if _, err := s.Store.UpsertLink(id, doclinks.Normalize(raw), api.Link{URL: raw, Title: title, Kind: kind, Source: source}); err != nil {
		return api.Work{}, err
	}
	return s.publishWork(id)
}

// DeleteLink forgets one of the work's links.
func (s *Server) DeleteLink(id string, n int) (api.Work, error) {
	if err := s.Store.DeleteLink(id, n); err != nil {
		return api.Work{}, err
	}
	return s.publishWork(id)
}

// publishWork tells the UIs a work changed. Unlike changed, it fetches
// nothing from Jira or GitHub.
func (s *Server) publishWork(id string) (api.Work, error) {
	w, err := s.Store.Get(id)
	if err != nil {
		return api.Work{}, err
	}
	s.publish("updated", w)
	return w, nil
}

func (s *Server) addLinkHandler(w http.ResponseWriter, r *http.Request) {
	var req api.AddLink
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	wk, err := s.AddLink(r.PathValue("id"), req)
	reply(w, http.StatusOK, wk, err)
}

func (s *Server) deleteLinkHandler(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil {
		http.Error(w, "bad link number", http.StatusBadRequest)
		return
	}
	wk, err := s.DeleteLink(r.PathValue("id"), n)
	reply(w, http.StatusOK, wk, err)
}

// LinkPR adds an existing pull request to a work by its address. Its
// state, checks and review come with the next refresh, started now.
func (s *Server) LinkPR(id, raw string) (api.Work, error) {
	repo, number, u, ok := doclinks.PullRequest(raw)
	if !ok {
		return api.Work{}, errors.New("not a GitHub pull request address: " + raw)
	}
	if _, err := s.Store.Get(id); err != nil {
		return api.Work{}, err
	}
	if _, err := s.Store.LinkPR(id, api.PR{Repo: repo, Number: number, URL: u}); err != nil {
		return api.Work{}, err
	}
	w, err := s.publishWork(id)
	s.Refresh()
	return w, err
}

// UnlinkPR removes a linked pull request from a work. The PR itself is
// untouched.
func (s *Server) UnlinkPR(id, raw string) (api.Work, error) {
	u := raw
	if _, _, canonical, ok := doclinks.PullRequest(raw); ok {
		u = canonical
	}
	if err := s.Store.UnlinkPR(id, u); err != nil {
		return api.Work{}, err
	}
	return s.publishWork(id)
}

func (s *Server) linkPRHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	wk, err := s.LinkPR(r.PathValue("id"), req.URL)
	reply(w, http.StatusOK, wk, err)
}

func (s *Server) unlinkPRHandler(w http.ResponseWriter, r *http.Request) {
	wk, err := s.UnlinkPR(r.PathValue("id"), r.URL.Query().Get("url"))
	reply(w, http.StatusOK, wk, err)
}
