package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"github.com/vaibhavkaul/lasagna/internal/cloud"
	"github.com/vaibhavkaul/lasagna/internal/reposcan"
)

// Cloud machines: machines Lasagna makes at a provider (Daytona for now)
// to run builds on. No agent runs on them. A provider's key is saved from
// the app over this API into <home>/providers, never echoed back; a new
// machine gets the scanned tools installed at first boot, and its progress
// is kept in <home>/boxes so the app can show it.

// knownProviders are the providers Lasagna can make machines at.
var knownProviders = []struct{ name, title, keyURL string }{
	{"daytona", "Daytona", cloud.DaytonaKeyURL},
}

// newProvider makes a provider client for a key; tests point it at a fake.
var newProvider = func(name, key string) cloud.Provider {
	switch name {
	case "daytona":
		return &cloud.Daytona{Key: key}
	}
	return nil
}

// Timeouts for a machine coming up: the provider booting it, then the
// first-boot install.
var (
	bootTimeout    = 10 * time.Minute
	installTimeout = 30 * time.Minute
	pollEvery      = 3 * time.Second
	listTimeout    = 5 * time.Second
)

type providerCheck struct {
	ok      bool
	err     string
	account cloud.Account
	key     string // the key it was checked with, to notice a change
	at      time.Time
}

type cloudState struct {
	mu     sync.Mutex
	checks map[string]providerCheck
}

var cloudStates sync.Map // *Server -> *cloudState

func (s *Server) cloudState() *cloudState {
	v, _ := cloudStates.LoadOrStore(s, &cloudState{checks: map[string]providerCheck{}})
	return v.(*cloudState)
}

func (s *Server) keys() cloud.Keys {
	return cloud.Keys{Dir: filepath.Join(s.StateDir, "providers")}
}

// provider is a configured provider's client, or nil without a key.
func (s *Server) provider(name string) cloud.Provider {
	key, _ := s.keys().Load(name)
	if key == "" {
		return nil
	}
	return newProvider(name, key)
}

// check asks the provider whether its key works, at most once a minute per
// key, and remembers the answer.
func (s *Server) check(ctx context.Context, name string, force bool) providerCheck {
	key, _ := s.keys().Load(name)
	cs := s.cloudState()
	cs.mu.Lock()
	c, ok := cs.checks[name]
	cs.mu.Unlock()
	if ok && !force && c.key == key && time.Since(c.at) < time.Minute {
		return c
	}
	c = providerCheck{key: key, at: time.Now()}
	if p := newProvider(name, key); p != nil && key != "" {
		cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		acct, err := p.Check(cctx)
		cancel()
		if err != nil {
			c.err = err.Error()
		} else {
			c.ok, c.account = true, acct
		}
	}
	cs.mu.Lock()
	cs.checks[name] = c
	cs.mu.Unlock()
	return c
}

// Providers is GET /providers: each known provider, set up or not, checked.
// The key never leaves the daemon.
func (s *Server) Providers(ctx context.Context) []api.Provider {
	out := []api.Provider{}
	for _, kp := range knownProviders {
		p := api.Provider{Name: kp.name, Title: kp.title, KeyURL: kp.keyURL}
		key, src := s.keys().Load(kp.name)
		if c := newProvider(kp.name, "x"); c != nil {
			p.PricePerVCPU, p.PricePerGiBMem = c.UnitPrices()
		}
		if key != "" {
			p.Configured, p.Source = true, src
			c := s.check(ctx, kp.name, false)
			p.OK, p.Error = c.ok, c.err
			p.Account, p.MaxVCPU, p.MaxMemoryGiB = c.account.Name, c.account.MaxVCPU, c.account.MaxMemoryGiB
		}
		out = append(out, p)
	}
	return out
}

func (s *Server) providersHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Providers(r.Context()))
}

func knownProvider(name string) bool {
	for _, kp := range knownProviders {
		if kp.name == name {
			return true
		}
	}
	return false
}

// SetProviderKey checks a key with the provider and, when it works, saves
// it. A key that doesn't work isn't saved, and the provider's answer is
// returned. The key is never logged or sent back.
func (s *Server) SetProviderKey(ctx context.Context, name, key string) (api.Provider, error) {
	if !knownProvider(name) {
		return api.Provider{}, errors.New("unknown provider " + name)
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return api.Provider{}, cloud.ErrEmptyKey
	}
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	_, err := newProvider(name, key).Check(cctx)
	cancel()
	if err != nil {
		return api.Provider{}, errors.New("the key didn't work: " + err.Error())
	}
	if err := s.keys().Save(name, key); err != nil {
		return api.Provider{}, err
	}
	s.check(ctx, name, true)
	s.forgetMachines()
	return s.providerStatus(ctx, name), nil
}

func (s *Server) providerStatus(ctx context.Context, name string) api.Provider {
	for _, p := range s.Providers(ctx) {
		if p.Name == name {
			return p
		}
	}
	return api.Provider{Name: name}
}

func (s *Server) setProviderHandler(w http.ResponseWriter, r *http.Request) {
	var req api.SetProviderKey
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, err := s.SetProviderKey(r.Context(), r.PathValue("name"), req.Key)
	req.Key = ""
	reply(w, http.StatusOK, p, err)
}

func (s *Server) removeProviderHandler(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !knownProvider(name) {
		http.Error(w, "unknown provider "+name, http.StatusNotFound)
		return
	}
	if err := s.keys().Remove(name); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.cloudState().mu.Lock()
	delete(s.cloudState().checks, name)
	s.cloudState().mu.Unlock()
	s.forgetMachines()
	writeJSON(w, http.StatusOK, s.providerStatus(r.Context(), name))
}

// Scan reads what the named repos (from the work dir) need.
func (s *Server) Scan(names []string) (api.ScanResult, error) {
	byName := map[string]string{}
	for _, r := range s.Repos() {
		byName[r.Name] = r.Path
	}
	var paths []string
	for _, n := range names {
		p, ok := byName[n]
		if !ok {
			return api.ScanResult{}, errors.New("no repo named " + n + " in the work dir")
		}
		paths = append(paths, p)
	}
	return reposcan.Scan(paths), nil
}

func (s *Server) scanHandler(w http.ResponseWriter, r *http.Request) {
	var names []string
	for _, n := range strings.Split(r.URL.Query().Get("repos"), ",") {
		if n = strings.TrimSpace(n); n != "" {
			names = append(names, n)
		}
	}
	res, err := s.Scan(names)
	reply(w, http.StatusOK, res, err)
}

// boxRecord is what Lasagna keeps about a cloud machine it made: how far
// its first-boot install got, and why it failed.
type boxRecord struct {
	Provider string     `json:"provider"`
	Phase    string     `json:"phase"`
	Error    string     `json:"error,omitempty"`
	LogTail  string     `json:"log_tail,omitempty"`
	Needs    []api.Need `json:"needs,omitempty"`
}

func (s *Server) boxPath(id string) string {
	return filepath.Join(s.StateDir, "boxes", filepath.Base(id)+".json")
}

func (s *Server) boxRecord(id string) (boxRecord, bool) {
	b, err := os.ReadFile(s.boxPath(id))
	if err != nil {
		return boxRecord{}, false
	}
	var r boxRecord
	return r, json.Unmarshal(b, &r) == nil
}

func (s *Server) saveBox(id string, r boxRecord) {
	_ = os.MkdirAll(filepath.Dir(s.boxPath(id)), 0o700)
	_ = writeJSONFile(s.boxPath(id), r)
	s.forgetMachines()
}

// NewMachine makes a cloud machine and, in the background, waits for it to
// boot and installs what it needs. It returns once the provider accepts
// it; GET /machines shows the rest.
func (s *Server) NewMachine(ctx context.Context, req api.NewMachine) (api.CloudBox, error) {
	p := s.provider(req.Provider)
	if p == nil {
		return api.CloudBox{}, errors.New(req.Provider + " isn't set up: add its API key in Settings > Providers")
	}
	if req.VCPU < 1 || req.MemoryGiB < 1 {
		return api.CloudBox{}, errors.New("choose at least 1 vCPU and 1 GiB of memory")
	}
	labels := map[string]string{}
	if len(req.Repos) > 0 {
		labels[cloud.LabelRepos] = strings.Join(req.Repos, ",")
	}
	spec := cloud.Spec{Name: strings.TrimSpace(req.Name), VCPU: req.VCPU, MemoryGiB: req.MemoryGiB,
		DiskGiB: cloud.DefaultDiskGiB, AutoStopMinutes: req.AutoStopMinutes, Labels: labels}
	cctx, cancel := context.WithTimeout(ctx, time.Minute)
	m, err := p.Create(cctx, spec)
	cancel()
	if err != nil {
		return api.CloudBox{}, err
	}
	s.saveBox(m.ID, boxRecord{Provider: req.Provider, Phase: api.PhaseCreating, Needs: req.Needs})
	go s.bringUp(p, m.ID, req.Needs)
	return s.cloudBox(p, m, req.Provider), nil
}

// bringUp waits for a new machine to run, then installs what it needs.
func (s *Server) bringUp(p cloud.Provider, id string, needs []api.Need) {
	rec, _ := s.boxRecord(id)
	fail := func(msg, tail string) {
		rec.Phase, rec.Error, rec.LogTail = api.PhaseFailed, msg, tail
		s.saveBox(id, rec)
	}
	deadline := time.Now().Add(bootTimeout)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
		m, err := p.Get(ctx, id)
		cancel()
		switch {
		case err == nil && m.State == cloud.Running:
		case err == nil && m.State == cloud.Failed:
			fail("the provider couldn't start it: "+m.Error, "")
			return
		case errors.Is(err, cloud.ErrNotFound):
			fail("the provider no longer has it", "")
			return
		case time.Now().After(deadline):
			fail("it didn't start within "+bootTimeout.String(), "")
			return
		default:
			time.Sleep(pollEvery)
			continue
		}
		break
	}
	rec.Phase = api.PhaseInstalling
	s.saveBox(id, rec)
	ctx, cancel := context.WithTimeout(context.Background(), installTimeout+time.Minute)
	res, err := p.Run(ctx, id, cloud.Bootstrap(needs), installTimeout)
	cancel()
	switch {
	case err != nil:
		fail("the install couldn't run: "+err.Error(), "")
	case res.ExitCode != 0:
		fail("the install stopped with exit code "+strconv.Itoa(res.ExitCode), tail(res.Output, 40))
	default:
		rec.Phase, rec.Error, rec.LogTail = api.PhaseReady, "", ""
		s.saveBox(id, rec)
	}
}

// tail is the last n lines of out.
func tail(out string, n int) string {
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func (s *Server) newMachineHandler(w http.ResponseWriter, r *http.Request) {
	var req api.NewMachine
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	box, err := s.NewMachine(r.Context(), req)
	reply(w, http.StatusOK, box, err)
}

// cloudBox is a provider machine as the app shows it.
func (s *Server) cloudBox(p cloud.Provider, m cloud.Machine, provider string) api.CloudBox {
	state := m.State
	switch state {
	case cloud.Starting:
		state = api.CloudStarting
	case cloud.Running:
		state = api.CloudRunning
	case cloud.Stopping:
		state = api.CloudStopping
	case cloud.Stopped:
		state = api.CloudStopped
	case cloud.Failed:
		state = api.CloudFailed
	case cloud.Deleting:
		state = api.CloudDeleting
	}
	box := api.CloudBox{ID: m.ID, Provider: provider, State: state, VCPU: m.VCPU, MemoryGiB: m.MemoryGiB,
		DiskGiB: m.DiskGiB, PricePerHour: p.Price(m.VCPU, m.MemoryGiB, m.DiskGiB),
		AutoStopMinutes: m.AutoStopMinutes, Error: m.Error}
	if v := m.Labels[cloud.LabelRepos]; v != "" {
		box.Repos = strings.Split(v, ",")
	}
	if !m.CreatedAt.IsZero() {
		box.CreatedAt = m.CreatedAt.Unix()
	}
	if !m.StartedAt.IsZero() {
		box.StartedAt = m.StartedAt.Unix()
		if state == api.CloudRunning {
			box.CostSoFar = box.PricePerHour * time.Since(m.StartedAt).Hours()
		}
	}
	if rec, ok := s.boxRecord(m.ID); ok {
		box.Phase = rec.Phase
		if rec.Phase == api.PhaseFailed {
			box.Error, box.LogTail = rec.Error, rec.LogTail
		}
	} else if state == api.CloudRunning {
		box.Phase = api.PhaseReady
	}
	return box
}

// cloudMachines lists every configured provider's machines, each within a
// few seconds; a provider that can't answer is left out.
func (s *Server) cloudMachines(ctx context.Context) []api.Machine {
	var out []api.Machine
	for _, kp := range knownProviders {
		p := s.provider(kp.name)
		if p == nil {
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, listTimeout)
		list, err := p.List(cctx)
		cancel()
		if err != nil {
			continue
		}
		sort.Slice(list, func(i, j int) bool { return list[i].CreatedAt.Before(list[j].CreatedAt) })
		for _, m := range list {
			box := s.cloudBox(p, m, kp.name)
			name := m.Name
			if name == "" {
				name = m.ID
			}
			out = append(out, api.Machine{Name: name, Online: box.State == api.CloudRunning, Cloud: &box})
		}
	}
	return out
}

// cloudAction starts, stops or deletes a cloud machine.
func (s *Server) cloudAction(ctx context.Context, provider, id, action string) error {
	p := s.provider(provider)
	if p == nil {
		return errors.New(provider + " isn't set up")
	}
	cctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	var err error
	switch action {
	case "start":
		err = p.Start(cctx, id)
	case "stop":
		err = p.Stop(cctx, id)
	case "delete":
		if err = p.Delete(cctx, id); err == nil || errors.Is(err, cloud.ErrNotFound) {
			err = nil
			_ = os.Remove(s.boxPath(id))
		}
	default:
		err = errors.New("unknown action " + action)
	}
	s.forgetMachines()
	return err
}

func (s *Server) cloudActionHandler(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		err := s.cloudAction(r.Context(), r.PathValue("provider"), r.PathValue("id"), action)
		reply(w, http.StatusOK, map[string]bool{"ok": err == nil}, err)
	}
}
