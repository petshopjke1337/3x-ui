package sub

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestMergeClashTemplateYAML(t *testing.T) {
	generatedProxies := []map[string]any{{"name": "node-1", "type": "vless"}}
	base := map[string]any{
		"proxies": generatedProxies,
		"proxy-groups": []map[string]any{{
			"name": "PROXY", "type": "select", "proxies": []string{"node-1"},
		}},
		"rules": []string{"MATCH,PROXY"},
	}
	raw := []byte(`
dns:
  enable: true
rule-providers:
  custom:
    type: http
    url: https://example.com/rules.txt
proxy-groups:
  - name: AUTO
    type: load-balance
    strategy: consistent-hashing
  - name: MANUAL
    type: select
    proxies: [DIRECT]
rules:
  - RULE-SET,custom,PROXY
  - MATCH,DIRECT
proxies:
  - name: must-not-replace-generated
`)

	if err := mergeClashTemplateYAML(base, raw, []string{"node-1"}); err != nil {
		t.Fatalf("mergeClashTemplateYAML: %v", err)
	}
	if !reflect.DeepEqual(base["proxies"], generatedProxies) {
		t.Fatalf("template replaced generated proxies: %#v", base["proxies"])
	}
	dns, ok := base["dns"].(map[string]any)
	if !ok || dns["enable"] != true {
		t.Fatalf("dns was not merged: %#v", base["dns"])
	}
	rules, ok := asAnySlice(base["rules"])
	if !ok || !reflect.DeepEqual(rules, []any{"RULE-SET,custom,PROXY", "MATCH,DIRECT"}) {
		t.Fatalf("rules = %#v", base["rules"])
	}
	groups, ok := asAnySlice(base["proxy-groups"])
	if !ok || len(groups) != 3 {
		t.Fatalf("proxy-groups = %#v", base["proxy-groups"])
	}
	auto := groups[0].(map[string]any)
	if auto["type"] != "load-balance" || !reflect.DeepEqual(auto["proxies"], []string{"node-1"}) {
		t.Fatalf("AUTO proxies = %#v", auto["proxies"])
	}
	manual := groups[1].(map[string]any)
	if !reflect.DeepEqual(manual["proxies"], []any{"DIRECT"}) {
		t.Fatalf("MANUAL proxies = %#v", manual["proxies"])
	}
	proxy := groups[2].(map[string]any)
	if proxy["name"] != "PROXY" || !reflect.DeepEqual(proxy["proxies"], []string{"node-1"}) {
		t.Fatalf("generated PROXY group = %#v", proxy)
	}
}

func TestTemplateKeepsManualProxyGroupMembers(t *testing.T) {
	base := map[string]any{
		"proxy-groups": []map[string]any{{
			"name": "PROXY", "type": "select", "proxies": []string{"generated-vless", "generated-office"},
		}},
	}
	raw := []byte(`
proxy-groups:
  - name: PROXY
    type: load-balance
    proxies:
      - vless
    strategy: consistent-hashing
  - name: OFFICE
    type: select
    proxies:
      - office
`)

	if err := mergeClashTemplateYAML(base, raw, []string{"generated-vless", "generated-office"}); err != nil {
		t.Fatalf("mergeClashTemplateYAML: %v", err)
	}
	groups, ok := asAnySlice(base["proxy-groups"])
	if !ok || len(groups) != 2 {
		t.Fatalf("proxy-groups = %#v", base["proxy-groups"])
	}
	proxy := groups[0].(map[string]any)
	if proxy["type"] != "load-balance" || !reflect.DeepEqual(proxy["proxies"], []any{"vless"}) {
		t.Fatalf("PROXY group = %#v", proxy)
	}
	office := groups[1].(map[string]any)
	if !reflect.DeepEqual(office["proxies"], []any{"office"}) {
		t.Fatalf("OFFICE group = %#v", office)
	}
}

func TestClashTemplateFileIsReloaded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mounted.yml")
	t.Setenv(subClashTemplateEnv, path)
	if err := os.WriteFile(path, []byte("mode: rule\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	first := map[string]any{}
	if err := mergeClashTemplateFile(first, nil); err != nil {
		t.Fatal(err)
	}
	if first["mode"] != "rule" {
		t.Fatalf("first mode = %#v", first["mode"])
	}

	if err := os.WriteFile(path, []byte("mode: global\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	second := map[string]any{}
	if err := mergeClashTemplateFile(second, nil); err != nil {
		t.Fatal(err)
	}
	if second["mode"] != "global" {
		t.Fatalf("reloaded mode = %#v", second["mode"])
	}
}

func TestExplicitClashTemplateMustExist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.yml")
	t.Setenv(subClashTemplateEnv, path)
	err := mergeClashTemplateFile(map[string]any{}, nil)
	if err == nil || !strings.Contains(err.Error(), "read Clash subscription template") {
		t.Fatalf("error = %v", err)
	}
}

func TestClashTemplateRejectsInvalidStructures(t *testing.T) {
	for name, raw := range map[string]string{
		"rules mapping":         "rules: {one: two}\n",
		"groups mapping":        "proxy-groups: {name: PROXY}\n",
		"group scalar":          "proxy-groups: [invalid]\n",
		"proxies scalar":        "proxy-groups: [{name: PROXY, proxies: vless}]\n",
		"empty proxy name":      "proxy-groups: [{name: PROXY, proxies: ['']}]\n",
		"non-string proxy name": "proxy-groups: [{name: PROXY, proxies: [42]}]\n",
		"malformed document":    "dns: [\n",
	} {
		t.Run(name, func(t *testing.T) {
			if err := mergeClashTemplateYAML(map[string]any{}, []byte(raw), nil); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}
