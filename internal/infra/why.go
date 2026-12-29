package infra

import (
	"context"
	"errors"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"capivaraflow/internal/container"
	"capivaraflow/internal/domain"
	"capivaraflow/internal/infra/access"
	"capivaraflow/internal/infra/resource"
	"capivaraflow/internal/infra/workload"
	"capivaraflow/internal/oci"
)

// Why says whether something works, following the path a visitor takes: the
// domain, its HTTPS, the firewall and what answers. Where it breaks it says
// why. A cause is named only when the server can see it (a container it
// needs is turned off, a volume is full, a port nobody listens on);
// otherwise there are the last lines the program wrote, and no guess.
type Why struct {
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Works   bool   `json:"works"`
	Summary string `json:"summary,omitempty"`
	Path    []Stop `json:"path"`
	// Reason is what was seen, Cause what is behind it, Solve what to do.
	// When it works, they are of a new version that does not, while the one
	// before goes on answering.
	Reason *Said  `json:"reason,omitempty"`
	Cause  *Said  `json:"cause,omitempty"`
	Solve  *Solve `json:"solve,omitempty"`
	// Lines are the last ones the program wrote, when no cause is known.
	Lines []string `json:"lines,omitempty"`
	// Refused is a container's last update, when it was given up on and the
	// version before is back: the path is that version's.
	Refused *Refused `json:"refused,omitempty"`
}

// Stop is one place on the path.
type Stop struct {
	// What: domain, https, firewall, port, copies, app or panel.
	What string `json:"what"`
	// State: ok, failed, starting, off (turned off by somebody) or note
	// (works, and there is something to know).
	State string `json:"state"`
	Said
}

// States of a stop.
const (
	stopOK       = "ok"
	stopFailed   = "failed"
	stopStarting = "starting"
	stopOff      = "off"
	stopNote     = "note"
)

// Said is a sentence: in English, and as a code with its words, so that a
// screen says it in the reader's language.
type Said struct {
	Code string            `json:"code"`
	Args map[string]string `json:"args,omitempty"`
	Text string            `json:"text"`
}

// Solve is what solves it: a command, the same as a change the panel does
// with a button, or something to do elsewhere, in words.
type Solve struct {
	Said
	Command string `json:"command,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Name    string `json:"name,omitempty"`
	// Action is done to it, or Set are the fields changed.
	Action string         `json:"action,omitempty"`
	Set    map[string]any `json:"set,omitempty"`
}

// Sayings are the sentences by code ({name}: a word that is filled in).
var Sayings = map[string]string{
	"domain":          "{name}",
	"domain.private":  "no domain leads to it: only this workspace reaches it",
	"domain.nowhere":  "{name} leads nowhere yet",
	"domain.nodns":    "{name}: this server finds no DNS record for it",
	"https.valid":     "valid until {date}",
	"https.manual":    "with capivaraflow's own certificate",
	"https.off":       "turned off: plain HTTP",
	"https.disabled":  "automatic HTTPS is not set up on this server: plain HTTP",
	"https.pending":   "the certificate is being made",
	"https.error":     "{error}",
	"firewall.open":   "open to everyone",
	"firewall.some":   "limited by {who}",
	"firewall.nobody": "{who} lets nobody in: the list {list} is empty",
	// The same of some paths of a domain, when they are not all alike.
	"firewall.path.open":   "{path}: open to everyone",
	"firewall.path.some":   "{path}: limited by {who}",
	"firewall.path.nobody": "{path}: closed to everyone, because the list {list} of {who} is empty",
	"port.open":            "{port} of the server",
	"port.closed":          "{port} of the server is closed: {error}",
	"copies":               "{name}: {ready} of {desired}",
	"copies.off":           "{name} is turned off",
	"copies.asleep":        "{name} is asleep: the next visitor wakes it",
	"copies.before":        "{name}: the version before answers until the new one works",
	"copies.gone":          "{name} is gone",
	"service":              "{name}: {ready} ready",
	"app":                  "{name}",
	"app.gone":             "the app {name} is gone",
	"redirect":             "visitors go to {name}",
	"redirect.back":        "visitors go to {name}, which sends them back",
	"panel":                "capivaraflow's own pages",

	"reason.ended":      "the program ended (exit code {code}): {line}",
	"reason.ended.mute": "the program ended (exit code {code}) and wrote nothing",
	"reason.ended.once": "the program ended (exit code {code})",
	"reason.port":       "nothing answers on port {port}",
	"reason.starting":   "it is still starting",
	"reason.late":       "no copy was ready within {time}",
	"reason.other":      "{text}",

	"cause.needs.off":     "the container {name}, which it uses, is turned off",
	"cause.needs.gone":    "the container {name}, which it uses, is gone",
	"cause.needs.broken":  "the container {name}, which it uses, does not work: {why}",
	"cause.volume":        "the volume {name} is full: {used} MB of {size} MB",
	"cause.memory":        "it needed more memory than its limit ({mb} MB)",
	"cause.memory.server": "it needed more memory than this server gives a container with no limit of its own",
	"cause.image.missing": "there is no image {image} in its registry",
	"cause.image.login":   "the registry refused the image {image}: it is private, or the login is wrong",
	"cause.image.built":   "the image {image} was never built on this server, or was removed from it",
	"cause.value":         "{text}",
	"cause.port.other":    "the program listens on port {listens}, not on {port}",
	"cause.port.others":   "the program listens on ports {listens}, not on {port}",
	"cause.port.none":     "the program listens on no port",
	"cause.off":           "somebody turned the container {name} off",
	"cause.gone":          "{name} was deleted",
	"cause.list":          "the list {list} has no address",
	"cause.nowhere":       "nobody said where the domain leads",
	"cause.circles":       "visitors go round in circles and never arrive",

	"solve.start":  "turn {name} on",
	"solve.volume": "give the volume more room, or delete files from it",
	"solve.memory": "give it more memory",
	"solve.image":  "choose an image that exists",
	"solve.build":  "build the image {name} again",
	"solve.built":  "build the image again, or choose one from a registry",
	"solve.login":  "make a Container registry connection and choose it in the container (registry)",
	"solve.port":   "tell the container the port its program listens on",
	"solve.to":     "say where the domain leads",
	"solve.arrive": "choose another domain for its visitors",
	"solve.list":   "add an address to the list",
	"solve.value":  "create it, or change the container to read another",
}

func say(code string, pairs ...string) Said {
	s := Said{Code: code, Text: Sayings[code]}
	for i := 0; i+1 < len(pairs); i += 2 {
		if s.Args == nil {
			s.Args = map[string]string{}
		}
		s.Args[pairs[i]] = pairs[i+1]
		s.Text = strings.ReplaceAll(s.Text, "{"+pairs[i]+"}", pairs[i+1])
	}
	return s
}

func said(code string, pairs ...string) *Said { s := say(code, pairs...); return &s }

func (w *Why) stop(what, state string, s Said) {
	w.Path = append(w.Path, Stop{What: what, State: state, Said: s})
	if state != stopOK && state != stopNote {
		w.Works = false
	}
}

// failed tells whether the path breaks somewhere.
func (w *Why) failed() bool {
	return slices.ContainsFunc(w.Path, func(s Stop) bool { return s.State == stopFailed })
}

// Why follows the path to a container or from a domain.
func (m *Manager) Why(ctx context.Context, ws, kind, name string) (Why, error) {
	w := Why{Kind: kind, Name: name, Works: true, Path: []Stop{}}
	o, err := m.Get(ctx, ws, kind, name)
	if err != nil {
		return w, err
	}
	switch kind {
	case "container":
		if err := m.whyContainer(ctx, ws, o, &w); err != nil {
			return w, err
		}
	case "domain":
		m.whyDomain(ctx, ws, o, &w)
	default:
		return w, domain.Invalid("kind", "only a container or a domain has a path to follow")
	}
	return w, nil
}

func (m *Manager) whyContainer(ctx context.Context, ws string, o resource.Object, w *Why) error {
	domains, err := m.gateway().LeadingTo(ctx, ws, "container", o.Name)
	if err != nil {
		return err
	}
	for _, d := range domains {
		do, err := m.Get(ctx, ws, "domain", d)
		if err != nil {
			continue
		}
		var spec resource.DomainSpec
		_ = resource.DecodeSpec(do, &spec)
		here := slices.DeleteFunc(spec.To, func(p resource.DomainPath) bool {
			return !slices.ContainsFunc(p.Targets, func(t resource.Target) bool { return t.Kind == "container" && t.Name == o.Name })
		})
		m.wayIn(ctx, ws, do, here, w)
	}
	var cs resource.ContainerSpec
	_ = resource.DecodeSpec(o, &cs)
	for _, p := range cs.Publish {
		if _, _, problem := m.gateway().PortState(p.Server); problem != "" {
			w.stop("port", stopFailed, say("port.closed", "port", strconv.Itoa(p.Server), "error", problem))
		} else {
			w.stop("port", stopOK, say("port.open", "port", strconv.Itoa(p.Server)))
		}
	}
	if len(cs.Publish) > 0 {
		m.whoMay(ctx, ws, "container/"+o.Name, nil, w)
	}
	if len(domains)+len(cs.Publish) == 0 {
		w.stop("domain", stopNote, say("domain.private"))
	}
	m.copies(ctx, ws, o, w, map[string]bool{})
	if o.Status != nil {
		w.Summary = o.Status.Summary
		st, _ := o.Status.Details.(domain.ServiceStatus)
		if st.Rollout != nil && st.Rollout.State == domain.RolloutRolledBack {
			w.Refused = refusedIn(st.Rollout)
		}
		if w.Works && st.Before() > 0 {
			next := Why{Works: true}
			m.current(ctx, ws, o, &next, map[string]bool{})
			if next.failed() {
				w.Reason, w.Cause, w.Solve, w.Lines = next.Reason, next.Cause, next.Solve, next.Lines
			}
		}
	}
	return nil
}

func (m *Manager) whyDomain(ctx context.Context, ws string, o resource.Object, w *Why) {
	var spec resource.DomainSpec
	_ = resource.DecodeSpec(o, &spec)
	if o.Status != nil {
		w.Summary = o.Status.Summary
	}
	if spec.Redirect != "" {
		m.wayIn(ctx, ws, o, nil, w)
		if o.Status == nil || o.Status.Reason != "Circles" {
			w.stop("redirect", stopOK, say("redirect", "name", spec.Redirect))
			return
		}
		w.stop("redirect", stopFailed, say("redirect.back", "name", spec.Redirect))
		w.Cause = said("cause.circles")
		w.Solve = &Solve{Said: say("solve.arrive"), Command: "capi domain edit " + o.Name + " --redirect DOMAIN", Kind: "domain", Name: o.Name}
		return
	}
	if len(spec.To) == 0 {
		w.stop("domain", stopOff, say("domain.nowhere", "name", o.Name))
		w.Cause = said("cause.nowhere")
		w.Solve = &Solve{Said: say("solve.to"), Command: "capi domain edit " + o.Name + " --to CONTAINER", Kind: "domain", Name: o.Name}
		return
	}
	m.wayIn(ctx, ws, o, spec.To, w)
	seen := map[string]bool{}
	for _, p := range spec.To {
		for _, t := range p.Targets {
			key := t.Kind + "/" + t.Name
			if seen[key] {
				continue
			}
			seen[key] = true
			m.target(ctx, ws, o.Name, t, w)
		}
	}
}

// target is what a domain leads to.
func (m *Manager) target(ctx context.Context, ws, host string, t resource.Target, w *Why) {
	gone := func(s Said, what string) {
		w.stop(what, stopFailed, s)
		if w.Cause == nil {
			w.Cause = said("cause.gone", "name", t.Name)
			w.Solve = &Solve{Said: say("solve.to"), Command: "capi domain edit " + host + " --to CONTAINER", Kind: "domain", Name: host}
		}
	}
	switch t.Kind {
	case resource.TargetPanel:
		w.stop("panel", stopOK, say("panel"))
	case "app":
		if _, err := m.Store.App(ctx, ws, t.Name); err != nil {
			gone(say("app.gone", "name", t.Name), "app")
			return
		}
		w.stop("app", stopOK, say("app", "name", t.Name))
	default:
		o, err := m.Get(ctx, ws, "container", t.Name)
		if err == nil {
			m.copies(ctx, ws, o, w, map[string]bool{})
			return
		}
		if ready, found := m.Workloads().Answering(ctx, ws, t.Name); found { // a service of one's own
			state := stopOK
			if ready == 0 {
				state = stopFailed
			}
			w.stop("copies", state, say("service", "name", t.Name, "ready", strconv.Itoa(ready)))
			return
		}
		gone(say("copies.gone", "name", t.Name), "copies")
	}
}

// wayIn is the domain, its HTTPS and who may come in at the paths of it
// that matter.
func (m *Manager) wayIn(ctx context.Context, ws string, o resource.Object, paths resource.DomainTo, w *Why) {
	if m.found(ctx, o.Name) {
		w.stop("domain", stopOK, say("domain", "name", o.Name))
	} else {
		w.stop("domain", stopNote, say("domain.nodns", "name", o.Name))
	}
	if cert, _ := details(o)["tls"].(*domain.CertStatus); cert != nil {
		switch cert.State {
		case "error":
			w.stop("https", stopFailed, say("https.error", "error", cert.Error))
			if w.Reason == nil {
				w.Reason = said("reason.other", "text", cert.Error)
			}
		case "issued", "manual":
			if cert.NotAfter != nil {
				w.stop("https", stopOK, say("https.valid", "date", cert.NotAfter.Format(time.DateOnly)))
			} else {
				w.stop("https", stopOK, say("https.manual"))
			}
		case "pending":
			w.stop("https", stopNote, say("https.pending"))
		case "off", "disabled":
			w.stop("https", stopNote, say("https."+cert.State))
		}
	}
	m.whoMay(ctx, ws, o.Name, paths, w)
}

// found reports whether the internet's names know a domain. Names only for
// this machine are not looked up, and doubt counts as found.
func (m *Manager) found(ctx context.Context, name string) bool {
	host := strings.TrimPrefix(name, "*.")
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	if host != name {
		host = "check." + host
	}
	look := m.LookupHost
	if look == nil {
		look = net.DefaultResolver.LookupHost
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_, err := look(ctx, host)
	var dns *net.DNSError
	return !errors.As(err, &dns) || !dns.IsNotFound
}

// whoMay says who the firewall lets in at a door: in one line, or in one for
// each group of paths of a domain that are not all alike.
func (m *Manager) whoMay(ctx context.Context, ws, door string, paths resource.DomainTo, w *Why) {
	doors, names := []string{door}, []string{"/"}
	if len(paths) > 0 {
		doors, names = nil, nil
	}
	for _, p := range paths {
		names = append(names, p.Path)
		doors = append(doors, door+strings.TrimSuffix(p.Path, "/"))
	}
	alike := map[string][]string{} // the paths by what limits them
	var order []access.Cover
	for i, c := range m.access().Covering(ctx, ws, doors...) {
		key := strings.Join(c.Names, ", ")
		if alike[key] == nil {
			order = append(order, c)
		}
		alike[key] = append(alike[key], names[i])
	}
	for _, c := range order {
		who, code := strings.Join(c.Names, ", "), "firewall."
		args := []string{"who", who}
		if len(order) > 1 {
			code, args = "firewall.path.", append(args, "path", strings.Join(alike[who], ", "))
		}
		switch {
		case c.Empty.List != "":
			w.stop("firewall", stopFailed, say(code+"nobody", append(args[2:], "who", c.Empty.Rule, "list", c.Empty.List)...))
			if w.Cause == nil {
				w.Cause = said("cause.list", "list", c.Empty.List)
				w.Solve = &Solve{Said: say("solve.list"), Command: "capi infra addresses edit " + c.Empty.List + " --cidrs 192.0.2.10", Kind: "addresses", Name: c.Empty.List}
			}
		case who != "":
			w.stop("firewall", stopOK, say(code+"some", args...))
		default:
			w.stop("firewall", stopOK, say(code+"open", args[2:]...))
		}
	}
}

// copies is a container's own place on the path, with what is wrong in it.
// seen holds the containers already looked at, so that two that use each
// other end.
func (m *Manager) copies(ctx context.Context, ws string, o resource.Object, w *Why, seen map[string]bool) {
	seen[o.Name] = true
	st, _ := o.Status.Details.(domain.ServiceStatus)
	switch o.Status.State {
	case resource.StateStopped:
		w.stop("copies", stopOff, say("copies.off", "name", o.Name))
		if w.Cause == nil {
			w.Cause, w.Solve = said("cause.off", "name", o.Name), start(o.Name)
		}
		return
	case resource.StateIdle:
		w.stop("copies", stopOK, say("copies.asleep", "name", o.Name))
		return
	}
	if st.Before() > 0 {
		w.stop("copies", stopOK, say("copies.before", "name", o.Name))
		return
	}
	m.current(ctx, ws, o, w, seen)
}

// current is the same of the copies of the version a container has now, of
// one that runs.
func (m *Manager) current(ctx context.Context, ws string, o resource.Object, w *Why, seen map[string]bool) {
	seen[o.Name] = true
	st, _ := o.Status.Details.(domain.ServiceStatus)
	n := []string{"name", o.Name, "ready", strconv.Itoa(st.Ready), "desired", strconv.Itoa(st.Desired)}
	var cs resource.ContainerSpec
	_ = resource.DecodeSpec(o, &cs)
	lines, port, listens := m.look(ctx, ws, o.Name, cs, st)
	if o.Status.State == resource.StateReady && port == 0 {
		w.stop("copies", stopOK, say("copies", n...))
		return
	}
	if port != 0 && len(listens) == 0 && justStarted(st, time.Now()) {
		switch { // it opens its port when it is done
		case st.LastError != "":
			port = 0 // it runs again after it failed, and that is what is wrong
		case st.Restarts == 0:
			port = 0
			if o.Status.State == resource.StateReady {
				w.stop("copies", stopStarting, say("copies", n...))
				if w.Reason == nil {
					w.Reason = said("reason.starting")
				}
				return
			}
		}
	}
	w.stop("copies", stopFailed, say("copies", n...))
	if w.Cause != nil {
		return // the first thing that breaks is the one to solve
	}
	w.Reason = reason(o, st, port, lines)
	w.Cause, w.Solve = m.cause(ctx, ws, o, cs, st, port, listens, seen)
	if w.Cause == nil && w.Reason.Code == "reason.starting" {
		w.Path[len(w.Path)-1].State = stopStarting // nothing went wrong so far
	} else if w.Cause == nil {
		w.Lines = lines
	}
}

// bootTime is how long a program may take to open its port before that is
// said to be what is wrong.
const bootTime = 30 * time.Second

// justStarted tells whether a copy started a moment ago.
func justStarted(st domain.ServiceStatus, now time.Time) bool {
	return slices.ContainsFunc(st.Replicas, func(r domain.ServiceReplica) bool {
		return r.Current && r.State == "running" && r.StartedAt != nil && now.Sub(*r.StartedAt) < bootTime
	})
}

func start(name string) *Solve {
	return &Solve{Said: say("solve.start", "name", name), Command: "capi container start " + name, Kind: "container", Name: name, Action: "start"}
}

// change is a solution that changes fields of a resource.
func change(code, kind, name string, set map[string]any, flags string) *Solve {
	return &Solve{Said: say(code), Command: resource.Command(kind) + " edit " + name + " " + flags, Kind: kind, Name: name, Set: set}
}

// look reads the last lines a container's copies wrote, tries its ports as
// a visitor's request would be brought to them (port: the first nobody
// answers on, 0 when all do or no copy runs) and reads what the program
// listens on, when the engine can tell.
func (m *Manager) look(ctx context.Context, ws, name string, cs resource.ContainerSpec, st domain.ServiceStatus) (lines []string, port int, listens []int) {
	if s, err := m.Orch.Get(ctx, ws, name); err == nil {
		var written []workload.LogLine
		for _, r := range st.Replicas {
			if r.Current { // what an old copy still at work writes says nothing of what is wrong
				some, _ := m.Workloads().WorkloadLogs(ctx, s, r.Name, 10)
				written = append(written, some...)
			}
		}
		slices.SortStableFunc(written, func(a, b workload.LogLine) int { return a.Time.Compare(b.Time) })
		for _, l := range written[max(0, len(written)-10):] {
			if text := strings.TrimSpace(l.Text); text != "" {
				lines = append(lines, text)
			}
		}
	}
	if m.Engine == nil {
		return lines, 0, nil
	}
	for _, r := range st.Replicas {
		if r.State != "running" || !r.Current {
			continue
		}
		for _, p := range cs.Port {
			dctx, cancel := context.WithTimeout(ctx, 2*time.Second)
			c, err := m.Engine.Dial(dctx, r.ID, p.Port)
			cancel()
			if err == nil {
				_ = c.Close()
				continue
			}
			port = p.Port
			if eng, ok := m.Engine.(container.Listener); ok {
				listens, _ = eng.Listening(ctx, r.ID)
			}
			return lines, port, listens
		}
		return lines, 0, nil
	}
	return lines, 0, nil
}

// reason says what was seen of a container that does not work.
func reason(o resource.Object, st domain.ServiceStatus, port int, lines []string) *Said {
	return seen(trouble(o, st), port, lines)
}

// seen says a problem the orchestrator noted: a program that ended with the
// last line it wrote, a port nobody answers on (0 when all are), or as it is.
func seen(problem string, port int, lines []string) *Said {
	if code := exitCode.FindStringSubmatch(problem); code != nil {
		if len(lines) == 0 {
			return said("reason.ended.mute", "code", code[1])
		}
		return said("reason.ended", "code", code[1], "line", short(telling(lines)))
	}
	switch {
	case port != 0:
		return said("reason.port", "port", strconv.Itoa(port))
	case problem != "":
		return said("reason.other", "text", problem)
	}
	return said("reason.starting")
}

// trouble is the last thing that went wrong, as the state tells it.
func trouble(o resource.Object, st domain.ServiceStatus) string {
	if st.LastError != "" {
		return st.LastError
	}
	return o.Status.Message
}

// telling is the line that says most of how a program ended: the last with
// a word such as error in it, since many write their version or where they
// were after it; else the last.
func telling(lines []string) string {
	for _, l := range slices.Backward(lines) {
		if errorWord.MatchString(l) {
			return strings.TrimSpace(l)
		}
	}
	return strings.TrimSpace(lines[len(lines)-1])
}

var (
	errorWord  = regexp.MustCompile(`(?i)error|fatal|panic|exception|failed|refused|denied`)
	exitCode   = regexp.MustCompile(`exit code (-?\d+)`)
	fullVolume = regexp.MustCompile(`(\S+) holds (\d+) MB of (\d+) MB`)
	noValue    = regexp.MustCompile(`there is no (secret|config) named "([^"]+)" in this workspace|(secret|config) "([^"]+)" has no key "([^"]+)"`)
)

// short is a line that fits in a sentence.
func short(s string) string {
	if r := []rune(s); len(r) > 200 {
		return string(r[:200]) + "…"
	}
	return s
}

// rebuild is how a missing image that was built on the server comes back: its
// build runs again, or whoever made it by other means makes it again.
func (m *Manager) rebuild(ctx context.Context, ws, container, image string) *Solve {
	builds, _ := m.Store.ImageBuilds(ctx, ws)
	for _, b := range builds {
		if ref, err := oci.ParseReference(image); err == nil && ref.Short() == b.Tag() {
			return &Solve{Said: say("solve.build", "name", b.Name), Command: "capi infra build run " + b.Name, Kind: "build", Name: b.Name, Action: "run"}
		}
	}
	return &Solve{Said: say("solve.built"), Command: "capi container edit " + container + " --image IMAGE:VERSION", Kind: "container", Name: container}
}

// cause is what is behind a container that does not work, when the server
// can see it, and what solves it.
func (m *Manager) cause(ctx context.Context, ws string, o resource.Object, cs resource.ContainerSpec, st domain.ServiceStatus, port int,
	listens []int, seen map[string]bool) (*Said, *Solve) {
	problem := trouble(o, st)
	if v := fullVolume.FindStringSubmatch(problem); v != nil {
		size, _ := strconv.Atoi(v[3])
		return said("cause.volume", "name", v[1], "used", v[2], "size", v[3]),
			change("solve.volume", "volume", v[1], map[string]any{"sizeMb": size * 2}, fmt.Sprintf("--size-mb %d", size*2))
	}
	if strings.Contains(problem, "ran out of memory") {
		mb := cs.MemoryMB
		if mb == 0 {
			return said("cause.memory.server"), &Solve{Said: say("solve.memory"), Command: "capi container edit " + o.Name + " --memory-mb MB", Kind: "container", Name: o.Name}
		}
		return said("cause.memory", "mb", strconv.FormatInt(mb, 10)),
			change("solve.memory", "container", o.Name, map[string]any{"memoryMb": mb * 2}, fmt.Sprintf("--memory-mb %d", mb*2))
	}
	if strings.Contains(problem, oci.ErrNotBuilt.Error()) {
		return said("cause.image.built", "image", cs.Image), m.rebuild(ctx, ws, o.Name, cs.Image)
	}
	if strings.Contains(problem, oci.ErrUnauthorized.Error()) {
		return said("cause.image.login", "image", cs.Image), &Solve{Said: say("solve.login"), Kind: "container", Name: o.Name}
	}
	if strings.Contains(problem, "image ") && strings.Contains(problem, " not found") {
		return said("cause.image.missing", "image", cs.Image),
			&Solve{Said: say("solve.image"), Command: "capi container edit " + o.Name + " --image IMAGE:VERSION", Kind: "container", Name: o.Name}
	}
	if v := noValue.FindStringSubmatch(problem); v != nil {
		kind, name, key := v[1], v[2], "KEY"
		if kind == "" {
			kind, name, key = v[3], v[4], v[5]
		}
		verb := "edit"
		if v[1] != "" {
			verb = "create"
		}
		return said("cause.value", "text", v[0]), &Solve{Said: say("solve.value"), Kind: kind, Name: name,
			Command: fmt.Sprintf("%s %s %s --data %s=VALUE", resource.Command(kind), verb, name, key)}
	}
	if c, s := m.needs(ctx, ws, cs, seen); c != nil {
		return c, s
	}
	if port == 0 {
		return nil, nil
	}
	at := strconv.Itoa(port)
	var open []string
	for _, p := range listens {
		open = append(open, strconv.Itoa(p))
	}
	switch {
	case listens == nil:
		return nil, nil // this engine does not tell
	case len(open) == 0:
		return said("cause.port.none"), nil
	case len(open) == 1 && len(cs.Port) == 1:
		n, _ := strconv.Atoi(open[0])
		return said("cause.port.other", "listens", open[0], "port", at),
			change("solve.port", "container", o.Name, map[string]any{"port": n}, "--port "+open[0])
	}
	return said("cause.port.others", "listens", strings.Join(open, ", "), "port", at),
		&Solve{Said: say("solve.port"), Command: "capi container edit " + o.Name + " --port PORT", Kind: "container", Name: o.Name}
}

// needs looks at the containers this one uses (with, and the variables that
// name one: db, db:5432, postgres://app@db/shop) for one that is off, gone
// or broken.
func (m *Manager) needs(ctx context.Context, ws string, cs resource.ContainerSpec, seen map[string]bool) (*Said, *Solve) {
	list, err := m.List(ctx, ws, "container", "")
	if err != nil {
		return nil, nil
	}
	by := map[string]resource.Object{}
	for _, o := range list {
		by[o.Name] = o
	}
	var used []string
	for _, n := range cs.With {
		n = strings.TrimPrefix(n, domain.ContainerConnection)
		if _, ok := by[n]; !ok {
			return said("cause.needs.gone", "name", n), nil
		}
		used = append(used, n)
	}
	for _, v := range cs.Env {
		if n := hostIn(v.Value); n != "" {
			used = append(used, n)
		}
	}
	slices.Sort(used)
	for _, n := range slices.Compact(used) {
		o, ok := by[n]
		if !ok || seen[n] || o.Status == nil {
			continue
		}
		if o.Status.State == resource.StateStopped {
			return said("cause.needs.off", "name", n), start(n)
		}
		if o.Status.State != resource.StateFailed {
			continue
		}
		inner := Why{Works: true}
		m.copies(ctx, ws, o, &inner, seen)
		if inner.Works {
			continue // only its update failed: the version before answers
		}
		why := o.Status.Message
		if inner.Cause != nil {
			why = inner.Cause.Text
		} else if inner.Reason != nil {
			why = inner.Reason.Text
		}
		if inner.Solve == nil {
			inner.Solve = &Solve{Command: "capi container show " + n, Kind: "container", Name: n}
		}
		return said("cause.needs.broken", "name", n, "why", why), inner.Solve
	}
	return nil, nil
}

var hostRe = regexp.MustCompile(`^(?:[a-z][a-z0-9+.-]*://(?:[^@/\s]*@)?)?([a-z0-9][a-z0-9-]*)(?::\d+)?(?:[/?].*)?$`)

// hostIn is the host a variable names, when it can be a container's.
func hostIn(v string) string {
	if m := hostRe.FindStringSubmatch(v); m != nil {
		return m[1]
	}
	return ""
}

// leading names the domains that lead to a container about to be deleted,
// for the warning: they stay, and lead to something gone.
func (m *Manager) leading(ctx context.Context, ws, name string) []string {
	domains, err := m.gateway().LeadingTo(ctx, ws, "container", name)
	if err != nil {
		return nil
	}
	return domains
}
