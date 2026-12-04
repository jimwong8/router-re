package sdwan

import (
	"reflect"
	"strings"
	"testing"
)

func greMesh() Mesh {
	return Mesh{
		Name: "wan", Transport: TransportGRE,
		Sites: []Site{
			{Name: "hq", PublicIP: "203.0.113.1", Subnets: []string{"10.1.0.0/24"}, TunnelIP: "10.255.0.1"},
			{Name: "branch-a", PublicIP: "198.51.100.2", Subnets: []string{"10.2.0.0/24"}, TunnelIP: "10.255.0.2"},
			{Name: "branch-b", PublicIP: "192.0.2.3", Subnets: []string{"10.3.0.0/24", "10.3.1.0/24"}, TunnelIP: "10.255.0.3"},
		},
	}
}

func ipsecMesh() Mesh {
	m := greMesh()
	m.Transport = TransportIPsec
	m.PSK = "s3cret-shared-key"
	for i := range m.Sites {
		m.Sites[i].TunnelIP = ""
	}
	return m
}

func TestValidate(t *testing.T) {
	if err := greMesh().Validate(); err != nil {
		t.Fatalf("valid gre mesh rejected: %v", err)
	}
	if err := ipsecMesh().Validate(); err != nil {
		t.Fatalf("valid ipsec mesh rejected: %v", err)
	}

	cases := []func(*Mesh){
		func(m *Mesh) { m.Name = "" },
		func(m *Mesh) { m.Transport = "wireguard-ish" },
		func(m *Mesh) { m.Sites = m.Sites[:1] },
		func(m *Mesh) { m.Sites[1].Name = "hq" },                     // duplicate
		func(m *Mesh) { m.Sites[1].PublicIP = "203.0.113.1" },        // shared public ip
		func(m *Mesh) { m.Sites[1].PublicIP = "nope" },
		func(m *Mesh) { m.Sites[1].Subnets = nil },
		func(m *Mesh) { m.Sites[1].Subnets = []string{"10.2.0.0"} },  // not CIDR
		func(m *Mesh) { m.Sites[1].TunnelIP = "" },                   // required for GRE
	}
	for i, mut := range cases {
		m := greMesh()
		mut(&m)
		if err := m.Validate(); err == nil {
			t.Fatalf("case %d accepted invalid mesh", i)
		}
	}

	noKey := ipsecMesh()
	noKey.PSK = "short"
	if err := noKey.Validate(); err == nil {
		t.Fatal("ipsec mesh accepted a short psk")
	}
}

func TestPlanGREFromHeadquarters(t *testing.T) {
	plan, err := greMesh().Plan("hq")
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(plan.GRE) != 2 {
		t.Fatalf("gre tunnels = %d, want 2 (one per peer)", len(plan.GRE))
	}
	// Names must be unique even when site names share a prefix: branch-a and
	// branch-b both start with "branch", and a name collision means the second
	// tunnel silently replaces the first.
	if plan.GRE[0].Name == plan.GRE[1].Name {
		t.Fatalf("two tunnels share the name %q", plan.GRE[0].Name)
	}
	for _, g := range plan.GRE {
		if len(g.Name) > 15 {
			t.Fatalf("interface name %q exceeds 15 chars", g.Name)
		}
	}
	if plan.GRE[0].Remote != "198.51.100.2" {
		t.Fatalf("first peer remote = %s, want 198.51.100.2", plan.GRE[0].Remote)
	}
	if plan.GRE[0].Local != "203.0.113.1" {
		t.Fatalf("local = %s, want this site's public ip", plan.GRE[0].Local)
	}
	// branch-b has two subnets -> two routes; branch-a one -> one route.
	if len(plan.Routes) != 3 {
		t.Fatalf("routes = %d, want 3 (%v)", len(plan.Routes), plan.Routes)
	}
	for _, rt := range plan.Routes {
		if !strings.HasPrefix(rt.Device, "gre-") {
			t.Fatalf("route %v does not point at a tunnel", rt)
		}
	}
	if len(plan.IPsec) != 0 {
		t.Fatal("ipsec conns emitted for a gre mesh")
	}
}

func TestPlanIsSymmetric(t *testing.T) {
	// The same document on two routers must mirror: A's remote is B, B's remote
	// is A, and the traffic selectors swap sides.
	a, err := ipsecMesh().Plan("hq")
	if err != nil {
		t.Fatalf("plan hq: %v", err)
	}
	b, err := ipsecMesh().Plan("branch-a")
	if err != nil {
		t.Fatalf("plan branch-a: %v", err)
	}
	var ab, ba bool
	for _, c := range a.IPsec {
		if c.Remote == "198.51.100.2" {
			ab = true
			if !reflect.DeepEqual(c.LocalTS, []string{"10.1.0.0/24"}) {
				t.Fatalf("hq local_ts = %v", c.LocalTS)
			}
			if !reflect.DeepEqual(c.RemoteTS, []string{"10.2.0.0/24"}) {
				t.Fatalf("hq remote_ts = %v", c.RemoteTS)
			}
		}
	}
	for _, c := range b.IPsec {
		if c.Remote == "203.0.113.1" {
			ba = true
			if !reflect.DeepEqual(c.LocalTS, []string{"10.2.0.0/24"}) {
				t.Fatalf("branch-a local_ts = %v", c.LocalTS)
			}
			if !reflect.DeepEqual(c.RemoteTS, []string{"10.1.0.0/24"}) {
				t.Fatalf("branch-a remote_ts = %v", c.RemoteTS)
			}
		}
	}
	if !ab || !ba {
		t.Fatalf("mesh not mirrored: hq->branch=%v branch->hq=%v", ab, ba)
	}
}

func TestPlanUnknownSite(t *testing.T) {
	if _, err := greMesh().Plan("nowhere"); err == nil {
		t.Fatal("plan accepted a site not in the mesh")
	}
}

func TestPlanDeterministic(t *testing.T) {
	first, _ := greMesh().Plan("hq")
	second, _ := greMesh().Plan("hq")
	if !reflect.DeepEqual(first, second) {
		t.Fatal("two plans from the same mesh differ")
	}
}

func TestGrenamesFitInterfaceLimit(t *testing.T) {
	m := Mesh{
		Name: "wan", Transport: TransportGRE,
		Sites: []Site{
			{Name: "headquarters", PublicIP: "203.0.113.1", Subnets: []string{"10.1.0.0/24"}, TunnelIP: "10.255.0.1"},
			{Name: "warehouse-north", PublicIP: "198.51.100.2", Subnets: []string{"10.2.0.0/24"}, TunnelIP: "10.255.0.2"},
		},
	}
	plan, err := m.Plan("headquarters")
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(plan.GRE[0].Name) > 15 {
		t.Fatalf("interface name %q exceeds the 15 char limit", plan.GRE[0].Name)
	}
	if err := plan.GRE[0].Validate(); err != nil {
		t.Fatalf("planned tunnel fails its own validation: %v", err)
	}
}

func TestNamesUniqueAcrossPrefixes(t *testing.T) {
	m := Mesh{
		Name: "wan", Transport: TransportIPsec, PSK: "s3cret-shared-key",
		Sites: []Site{
			{Name: "branch-alpha", PublicIP: "203.0.113.1", Subnets: []string{"10.1.0.0/24"}},
			{Name: "branch-beta", PublicIP: "198.51.100.2", Subnets: []string{"10.2.0.0/24"}},
			{Name: "branch-gamma", PublicIP: "192.0.2.3", Subnets: []string{"10.3.0.0/24"}},
		},
	}
	plan, err := m.Plan("branch-alpha")
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	seen := map[string]bool{}
	for _, c := range plan.IPsec {
		if seen[c.Name] {
			t.Fatalf("duplicate conn name %q", c.Name)
		}
		seen[c.Name] = true
	}
	gre, _ := func() (Plan, error) {
		g := m
		g.Transport = TransportGRE
		for i := range g.Sites {
			g.Sites[i].TunnelIP = "10.255.0." + string(rune('1'+i))
		}
		return g.Plan("branch-alpha")
	}()
	greSeen := map[string]bool{}
	for _, g := range gre.GRE {
		if greSeen[g.Name] {
			t.Fatalf("duplicate gre name %q", g.Name)
		}
		greSeen[g.Name] = true
	}
}
