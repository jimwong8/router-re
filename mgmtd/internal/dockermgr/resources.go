package dockermgr

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
)

var (
	// ErrNotReady is returned for resource operations when dockerd is not running.
	ErrNotReady        = errors.New("docker engine is not ready")
	containerIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)
	imageIDPattern     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:+-]{0,127}$`)
	imageRefPattern    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/:@+-]{0,255}$`)
	networkNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)
)

type Container struct {
	ID        string `json:"id"`
	Image     string `json:"image"`
	Command   string `json:"command"`
	CreatedAt string `json:"created_at"`
	Status    string `json:"status"`
	State     string `json:"state"`
	Names     string `json:"names"`
	Ports     string `json:"ports"`
	ImageID   string `json:"image_id,omitempty"`
	Labels    string `json:"labels,omitempty"`
}

type Image struct {
	ID         string `json:"id"`
	Repository string `json:"repository"`
	Tag        string `json:"tag"`
	CreatedAt  string `json:"created_at"`
	Size       string `json:"size"`
	Containers string `json:"containers,omitempty"`
	Digest     string `json:"digest,omitempty"`
}

type Network struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Driver    string `json:"driver"`
	Scope     string `json:"scope"`
	CreatedAt string `json:"created_at"`
	Internal  string `json:"internal"`
	IPv6      string `json:"ipv6"`
	Labels    string `json:"labels,omitempty"`
}

type Volume struct {
	Name       string `json:"name"`
	Driver     string `json:"driver"`
	Scope      string `json:"scope"`
	Mountpoint string `json:"mountpoint"`
	Labels     string `json:"labels,omitempty"`
}

type DiskUsage struct {
	Type        string `json:"type"`
	Active      string `json:"active"`
	Size        string `json:"size"`
	Reclaimable string `json:"reclaimable"`
	TotalCount  string `json:"total_count"`
}

func (m *Manager) run(timeout string, args ...string) (string, error) {
	if m.R == nil {
		m.R = execx.DefaultRunner{}
	}
	argv := append([]string{timeout, "docker"}, args...)
	return m.R.Run("timeout", argv...)
}

func (m *Manager) runCompose(timeout string, args ...string) (string, error) {
	if m.R == nil {
		m.R = execx.DefaultRunner{}
	}
	argv := append([]string{timeout, "docker-compose"}, args...)
	return m.R.Run("timeout", argv...)
}

func requireReady(st Status) error {
	if !st.Active {
		return ErrNotReady
	}
	return nil
}

// invalidateStatusIf records a successful mutation: the cached Status is
// dropped so the next request re-probes engine state instead of serving a
// pre-action snapshot. Failed commands leave the cache alone — nothing changed.
func (m *Manager) invalidateStatusIf(err error) error {
	if err == nil {
		m.InvalidateStatus()
	}
	return err
}

func jsonLines[T any](out string) ([]T, error) {
	items := make([]T, 0)
	s := bufio.NewScanner(strings.NewReader(out))
	s.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if line == "" {
			continue
		}
		var item T
		if err := json.Unmarshal([]byte(line), &item); err != nil {
			return nil, fmt.Errorf("decode docker JSON line: %w", err)
		}
		items = append(items, item)
	}
	if err := s.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

// Containers returns all containers, including stopped ones.
func (m *Manager) Containers() ([]Container, error) {
	if err := requireReady(m.Status()); err != nil {
		return nil, err
	}
	out, err := m.run("8s", "ps", "-a", "--no-trunc", "--format", "{{json .}}")
	if err != nil {
		return nil, err
	}
	return jsonLines[Container](out)
}

// ContainerAction performs a whitelisted lifecycle action.
func (m *Manager) ContainerAction(id, action string) (string, error) {
	if !containerIDPattern.MatchString(id) {
		return "", errors.New("invalid container id")
	}
	switch action {
	case "start", "stop", "restart", "pause", "unpause", "kill", "remove":
	default:
		return "", errors.New("invalid container action")
	}
	if err := requireReady(m.Status()); err != nil {
		return "", err
	}
	cmd := action
	args := []string{id}
	if action == "remove" {
		cmd = "rm"
		args = append([]string{"-f"}, args...)
	}
	out, err := m.run("30s", append([]string{cmd}, args...)...)
	return out, m.invalidateStatusIf(err)
}

// Images returns the local image list.
func (m *Manager) Images() ([]Image, error) {
	if err := requireReady(m.Status()); err != nil {
		return nil, err
	}
	out, err := m.run("8s", "images", "--no-trunc", "--format", "{{json .}}")
	if err != nil {
		return nil, err
	}
	return jsonLines[Image](out)
}

// PullImage pulls a validated image reference.
func (m *Manager) PullImage(ref string) (string, error) {
	if !imageRefPattern.MatchString(ref) {
		return "", errors.New("invalid image reference")
	}
	if err := requireReady(m.Status()); err != nil {
		return "", err
	}
	out, err := m.run("180s", "pull", ref)
	return out, m.invalidateStatusIf(err)
}

// RemoveImage removes a local image.
func (m *Manager) RemoveImage(id string) (string, error) {
	if !imageIDPattern.MatchString(id) {
		return "", errors.New("invalid image id")
	}
	if err := requireReady(m.Status()); err != nil {
		return "", err
	}
	out, err := m.run("30s", "rmi", id)
	return out, m.invalidateStatusIf(err)
}

// Networks returns Docker networks.
func (m *Manager) Networks() ([]Network, error) {
	if err := requireReady(m.Status()); err != nil {
		return nil, err
	}
	out, err := m.run("8s", "network", "ls", "--no-trunc", "--format", "{{json .}}")
	if err != nil {
		return nil, err
	}
	return jsonLines[Network](out)
}

// CreateNetwork creates a Docker network with a whitelisted driver.
func (m *Manager) CreateNetwork(name, driver string) (string, error) {
	if !networkNamePattern.MatchString(name) {
		return "", errors.New("invalid network name")
	}
	if driver == "" {
		driver = "bridge"
	}
	switch driver {
	case "bridge", "host", "overlay", "macvlan", "ipvlan", "none":
	default:
		return "", errors.New("invalid network driver")
	}
	if err := requireReady(m.Status()); err != nil {
		return "", err
	}
	out, err := m.run("30s", "network", "create", "--driver", driver, name)
	return out, m.invalidateStatusIf(err)
}

// RemoveNetwork removes a Docker network.
func (m *Manager) RemoveNetwork(id string) (string, error) {
	if !containerIDPattern.MatchString(id) {
		return "", errors.New("invalid network id")
	}
	if err := requireReady(m.Status()); err != nil {
		return "", err
	}
	out, err := m.run("30s", "network", "rm", id)
	return out, m.invalidateStatusIf(err)
}

// Volumes returns Docker volumes.
func (m *Manager) Volumes() ([]Volume, error) {
	if err := requireReady(m.Status()); err != nil {
		return nil, err
	}
	out, err := m.run("8s", "volume", "ls", "--format", "{{json .}}")
	if err != nil {
		return nil, err
	}
	return jsonLines[Volume](out)
}

// RemoveVolume removes a Docker volume.
func (m *Manager) RemoveVolume(name string) (string, error) {
	if !networkNamePattern.MatchString(name) {
		return "", errors.New("invalid volume name")
	}
	if err := requireReady(m.Status()); err != nil {
		return "", err
	}
	out, err := m.run("30s", "volume", "rm", name)
	return out, m.invalidateStatusIf(err)
}

// SystemDF returns Docker disk usage grouped by resource type.
func (m *Manager) SystemDF() ([]DiskUsage, error) {
	if err := requireReady(m.Status()); err != nil {
		return nil, err
	}
	out, err := m.run("8s", "system", "df", "--format", "{{json .}}")
	if err != nil {
		return nil, err
	}
	return jsonLines[DiskUsage](out)
}

var (
	containerNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
	portMappingPattern   = regexp.MustCompile(`^[0-9]{1,5}:[0-9]{1,5}(/(tcp|udp))?$`)
	envPattern           = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=.+$`)
	volumeMappingPattern = regexp.MustCompile(`^[A-Za-z0-9_./-]+:[A-Za-z0-9_./-]+$`)
)

type ContainerCreateRequest struct {
	Name    string   `json:"name"`
	Image   string   `json:"image"`
	Command string   `json:"command"`
	Ports   []string `json:"ports"`
	Env     []string `json:"env"`
	Volumes []string `json:"volumes"`
	Restart string   `json:"restart"`
}

// CreateContainer starts a detached container from a validated request.
func (m *Manager) CreateContainer(req ContainerCreateRequest) (string, error) {
	if !imageRefPattern.MatchString(req.Image) {
		return "", errors.New("invalid image reference")
	}
	if req.Name != "" && !containerNamePattern.MatchString(req.Name) {
		return "", errors.New("invalid container name")
	}
	if req.Restart == "" {
		req.Restart = "no"
	}
	switch req.Restart {
	case "no", "always", "unless-stopped", "on-failure":
	default:
		return "", errors.New("invalid restart policy")
	}
	for _, p := range req.Ports {
		if !portMappingPattern.MatchString(p) {
			return "", errors.New("invalid port mapping")
		}
	}
	for _, e := range req.Env {
		if !envPattern.MatchString(e) {
			return "", errors.New("invalid environment variable")
		}
	}
	for _, v := range req.Volumes {
		if !volumeMappingPattern.MatchString(v) {
			return "", errors.New("invalid volume mapping")
		}
	}
	if err := requireReady(m.Status()); err != nil {
		return "", err
	}
	args := []string{"run", "-d"}
	if req.Name != "" {
		args = append(args, "--name", req.Name)
	}
	if req.Restart != "no" {
		args = append(args, "--restart", req.Restart)
	}
	for _, p := range req.Ports {
		args = append(args, "-p", p)
	}
	for _, e := range req.Env {
		args = append(args, "-e", e)
	}
	for _, v := range req.Volumes {
		args = append(args, "-v", v)
	}
	args = append(args, req.Image)
	if cmd := strings.TrimSpace(req.Command); cmd != "" {
		args = append(args, strings.Fields(cmd)...)
	}
	out, err := m.run("180s", args...)
	return out, m.invalidateStatusIf(err)
}

// CreateVolume creates a local volume with a whitelisted driver.
func (m *Manager) CreateVolume(name, driver string) (string, error) {
	if !networkNamePattern.MatchString(name) {
		return "", errors.New("invalid volume name")
	}
	if driver == "" {
		driver = "local"
	}
	switch driver {
	case "local", "nfs", "tmpfs":
	default:
		return "", errors.New("invalid volume driver")
	}
	if err := requireReady(m.Status()); err != nil {
		return "", err
	}
	out, err := m.run("30s", "volume", "create", "--driver", driver, name)
	return out, m.invalidateStatusIf(err)
}

// ContainerDetail returns a compact inspect view for the UI.
func (m *Manager) ContainerDetail(id string) (map[string]interface{}, error) {
	if !containerIDPattern.MatchString(id) {
		return nil, errors.New("invalid container id")
	}
	if err := requireReady(m.Status()); err != nil {
		return nil, err
	}
	out, err := m.run("8s", "inspect", id)
	if err != nil {
		return nil, err
	}
	var arr []map[string]interface{}
	if err := json.Unmarshal([]byte(out), &arr); err != nil {
		return nil, fmt.Errorf("decode docker inspect: %w", err)
	}
	if len(arr) == 0 {
		return nil, errors.New("container not found")
	}
	d := arr[0]
	name, _ := d["Name"].(string)
	state, _ := d["State"].(map[string]interface{})
	config, _ := d["Config"].(map[string]interface{})
	host, _ := d["HostConfig"].(map[string]interface{})
	networks, _ := d["NetworkSettings"].(map[string]interface{})
	return map[string]interface{}{
		"id":          d["Id"],
		"name":        strings.TrimPrefix(name, "/"),
		"image":       config["Image"],
		"state":       state,
		"host_config": map[string]interface{}{"RestartPolicy": host["RestartPolicy"], "Binds": host["Binds"], "PortBindings": host["PortBindings"]},
		"network":     networks,
		"created":     d["Created"],
		"path":        d["Path"],
		"args":        d["Args"],
	}, nil
}

// ContainerLogs returns bounded, timestamped logs.
func (m *Manager) ContainerLogs(id string, tail int) (string, error) {
	if !containerIDPattern.MatchString(id) {
		return "", errors.New("invalid container id")
	}
	if tail <= 0 {
		tail = 500
	}
	if tail > 2000 {
		tail = 2000
	}
	if err := requireReady(m.Status()); err != nil {
		return "", err
	}
	out, err := m.run("8s", "logs", "--tail", strconv.Itoa(tail), "--timestamps", id)
	if err != nil {
		return "", err
	}
	const maxLog = 256 * 1024
	if len(out) > maxLog {
		out = out[:maxLog] + "\n...[truncated 256KiB]"
	}
	return out, nil
}

type ContainerStats struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	CPUPerc  string `json:"cpu_perc"`
	MemUsage string `json:"mem_usage"`
	MemPerc  string `json:"mem_perc"`
	NetIO    string `json:"net_io"`
	BlockIO  string `json:"block_io"`
	PIDs     string `json:"pids"`
}

// ContainerStats returns a single non-streaming sample.
func (m *Manager) ContainerStats(id string) (ContainerStats, error) {
	var st ContainerStats
	if !containerIDPattern.MatchString(id) {
		return st, errors.New("invalid container id")
	}
	if err := requireReady(m.Status()); err != nil {
		return st, err
	}
	out, err := m.run("8s", "stats", "--no-stream", "--format", "{{json .}}", id)
	if err != nil {
		return st, err
	}
	line := strings.TrimSpace(strings.Split(out, "\n")[0])
	if line == "" {
		return st, errors.New("empty docker stats output")
	}
	var wire struct {
		ID       string `json:"ID"`
		Name     string `json:"Name"`
		CPUPerc  string `json:"CPUPerc"`
		MemUsage string `json:"MemUsage"`
		MemPerc  string `json:"MemPerc"`
		NetIO    string `json:"NetIO"`
		BlockIO  string `json:"BlockIO"`
		PIDs     string `json:"PIDs"`
	}
	if err := json.Unmarshal([]byte(line), &wire); err != nil {
		return st, fmt.Errorf("decode docker stats: %w", err)
	}
	st = ContainerStats{ID: wire.ID, Name: wire.Name, CPUPerc: wire.CPUPerc, MemUsage: wire.MemUsage, MemPerc: wire.MemPerc, NetIO: wire.NetIO, BlockIO: wire.BlockIO, PIDs: wire.PIDs}
	return st, nil
}

var execAllowed = map[string]struct{}{
	"ls": {}, "ps": {}, "df": {}, "du": {}, "free": {}, "cat": {},
	"head": {}, "tail": {}, "grep": {}, "find": {}, "ip": {}, "ss": {},
	"netstat": {}, "top": {}, "env": {}, "printenv": {}, "id": {}, "whoami": {},
}

// Exec runs a whitelisted read-only diagnostic binary inside a container.
// It never uses a shell and never allows arbitrary interpreters.
func (m *Manager) Exec(id string, argv []string) (string, error) {
	if !containerIDPattern.MatchString(id) {
		return "", errors.New("invalid container id")
	}
	if len(argv) == 0 || len(argv) > 16 {
		return "", errors.New("invalid exec argv")
	}
	if _, ok := execAllowed[argv[0]]; !ok {
		return "", errors.New("exec binary not allowed")
	}
	total := 0
	for _, a := range argv {
		if strings.ContainsRune(a, 0) {
			return "", errors.New("invalid exec arg")
		}
		total += len(a)
	}
	if total > 1024 {
		return "", errors.New("exec argv too long")
	}
	if err := requireReady(m.Status()); err != nil {
		return "", err
	}
	args := append([]string{"exec", id}, argv...)
	out, err := m.run("30s", args...)
	// exec is read-only and its whitelist (ls/ps/df/cat/...) cannot change engine
	// state, so it deliberately does not invalidate the Status cache.
	return out, err
}

type ComposeProject struct {
	Name string `json:"name"`
	File string `json:"file"`
}

var composeRoots = []string{"/srv/docker", "/opt/docker", "/var/lib/docker-projects"}

// ComposeProjects scans only the approved project roots.
func (m *Manager) ComposeProjects() ([]ComposeProject, error) {
	items := make([]ComposeProject, 0)
	for _, root := range composeRoots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() || !networkNamePattern.MatchString(e.Name()) {
				continue
			}
			dir := filepath.Join(root, e.Name())
			for _, fn := range []string{"docker-compose.yml", "docker-compose.yaml", "compose.yml", "compose.yaml"} {
				p := filepath.Join(dir, fn)
				if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
					items = append(items, ComposeProject{Name: e.Name(), File: p})
					break
				}
			}
		}
	}
	return items, nil
}

type ComposeStatus struct {
	Project    string `json:"project"`
	Services   int    `json:"services"`
	Containers int    `json:"containers"`
	Running    int    `json:"running"`
	State      string `json:"state"`
	File       string `json:"file"`
}

func countLines(s string) int {
	n := 0
	for _, line := range strings.Split(s, "\n") {
		if strings.TrimSpace(line) != "" {
			n++
		}
	}
	return n
}

// ComposeStatus returns service/container/running counts for one project.
func (m *Manager) ComposeStatus(project string) (ComposeStatus, error) {
	var st ComposeStatus
	file, err := m.composeFile(project)
	if err != nil {
		return st, err
	}
	services, err := m.runCompose("8s", "-f", file, "-p", project, "ps", "--services")
	if err != nil {
		return st, err
	}
	containers, err := m.runCompose("8s", "-f", file, "-p", project, "ps", "-q")
	if err != nil {
		return st, err
	}
	running, err := m.runCompose("8s", "-f", file, "-p", project, "ps", "--filter", "status=running", "-q")
	if err != nil {
		return st, err
	}
	st = ComposeStatus{Project: project, Services: countLines(services), Containers: countLines(containers), Running: countLines(running), File: file}
	if st.Running > 0 {
		st.State = "running"
	} else if st.Containers > 0 {
		st.State = "stopped"
	} else {
		st.State = "created"
	}
	return st, nil
}

// GetComposeProject returns the YAML for a registered project.
func (m *Manager) GetComposeProject(project string) (string, string, error) {
	file, err := m.composeFile(project)
	if err != nil {
		return "", "", err
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return "", "", err
	}
	return file, string(b), nil
}

func (m *Manager) composeFile(project string) (string, error) {
	if !networkNamePattern.MatchString(project) {
		return "", errors.New("invalid compose project")
	}
	for _, root := range composeRoots {
		for _, fn := range []string{"docker-compose.yml", "docker-compose.yaml", "compose.yml", "compose.yaml"} {
			p := filepath.Join(root, project, fn)
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
				return p, nil
			}
		}
	}
	return "", errors.New("compose project not found")
}

// SaveComposeProject creates or edits a whitelisted Compose project YAML.
func (m *Manager) SaveComposeProject(project, yaml string, create bool) (string, error) {
	if !networkNamePattern.MatchString(project) {
		return "", errors.New("invalid compose project")
	}
	if len(yaml) == 0 || len(yaml) > 256*1024 {
		return "", errors.New("compose yaml must be 1..256KiB")
	}
	if !strings.Contains(yaml, "services:") {
		return "", errors.New("compose yaml must contain services:")
	}
	var dir, file string
	if create {
		if _, err := m.composeFile(project); err == nil {
			return "", errors.New("compose project already exists")
		}
		createRoot := "/srv/docker"
		if len(composeRoots) > 0 {
			createRoot = composeRoots[0]
		}
		dir = filepath.Join(createRoot, project)
		file = filepath.Join(dir, "docker-compose.yml")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
	} else {
		var err error
		file, err = m.composeFile(project)
		if err != nil {
			return "", err
		}
		dir = filepath.Dir(file)
	}
	tmp := filepath.Join(dir, ".docker-compose.yml.tmp")
	if err := os.WriteFile(tmp, []byte(yaml), 0o600); err != nil {
		return "", err
	}
	defer os.Remove(tmp)
	if _, err := m.runCompose("15s", "-f", tmp, "-p", project, "config", "-q"); err != nil {
		return "", fmt.Errorf("compose validation failed: %w", err)
	}
	if err := os.Rename(tmp, file); err != nil {
		return "", err
	}
	if err := os.Chmod(file, 0o644); err != nil {
		return "", err
	}
	return file, nil
}

// ComposeAction runs lifecycle actions for a whitelisted project directory.
func (m *Manager) ComposeAction(project, action string, confirm bool) (string, error) {
	if !networkNamePattern.MatchString(project) {
		return "", errors.New("invalid compose project")
	}
	switch action {
	case "up", "down", "restart", "stop", "pull", "logs":
	default:
		return "", errors.New("invalid compose action")
	}
	if action == "down" && !confirm {
		return "", errors.New("confirm required")
	}
	if err := requireReady(m.Status()); err != nil {
		return "", err
	}
	var file string
	for _, root := range composeRoots {
		for _, fn := range []string{"docker-compose.yml", "docker-compose.yaml", "compose.yml", "compose.yaml"} {
			p := filepath.Join(root, project, fn)
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
				file = p
				break
			}
		}
		if file != "" {
			break
		}
	}
	if file == "" {
		return "", errors.New("compose project not found")
	}
	timeout := "30s"
	args := []string{"-f", file, "-p", project}
	switch action {
	case "up":
		args = append(args, "up", "-d")
		timeout = "180s"
	case "down":
		args = append(args, "down")
	case "restart":
		args = append(args, "restart")
	case "stop":
		args = append(args, "stop")
	case "pull":
		args = append(args, "pull")
		timeout = "180s"
	case "logs":
		// logs is read-only; do not pay an extra probe for it.
		args = append(args, "logs", "--tail", "200")
		timeout = "8s"
	}
	out, err := m.runCompose(timeout, args...)
	if action != "logs" {
		err = m.invalidateStatusIf(err)
	}
	return out, err
}
