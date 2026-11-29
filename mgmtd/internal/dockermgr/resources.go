package dockermgr

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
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

func requireReady(st Status) error {
	if !st.Active {
		return ErrNotReady
	}
	return nil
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
	if action == "remove" {
		cmd = "rm"
	}
	return m.run("30s", cmd, id)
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
	return m.run("180s", "pull", ref)
}

// RemoveImage removes a local image.
func (m *Manager) RemoveImage(id string) (string, error) {
	if !imageIDPattern.MatchString(id) {
		return "", errors.New("invalid image id")
	}
	if err := requireReady(m.Status()); err != nil {
		return "", err
	}
	return m.run("30s", "rmi", id)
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
	return m.run("30s", "network", "create", "--driver", driver, name)
}

// RemoveNetwork removes a Docker network.
func (m *Manager) RemoveNetwork(id string) (string, error) {
	if !containerIDPattern.MatchString(id) {
		return "", errors.New("invalid network id")
	}
	if err := requireReady(m.Status()); err != nil {
		return "", err
	}
	return m.run("30s", "network", "rm", id)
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
	return m.run("30s", "volume", "rm", name)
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
