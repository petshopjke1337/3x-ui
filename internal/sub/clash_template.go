package sub

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	yaml "github.com/goccy/go-yaml"

	"github.com/mhsanaei/3x-ui/v3/internal/config"
)

const subClashTemplateEnv = "XUI_SUB_CLASH_TEMPLATE"

// mergeClashTemplateFile merges the administrator-owned part of a Clash
// configuration into the generated subscription. The file is deliberately
// read for every request so a bind-mounted template can be updated without
// restarting the panel.
func mergeClashTemplateFile(base map[string]any, proxyNames []string) error {
	path, explicitlyConfigured := clashTemplatePath()
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && !explicitlyConfigured {
			return nil
		}
		return fmt.Errorf("read Clash subscription template %q: %w", path, err)
	}
	if err := mergeClashTemplateYAML(base, raw, proxyNames); err != nil {
		return fmt.Errorf("merge Clash subscription template %q: %w", path, err)
	}
	return nil
}

func clashTemplatePath() (string, bool) {
	if path := strings.TrimSpace(os.Getenv(subClashTemplateEnv)); path != "" {
		return path, true
	}
	return filepath.Join(config.GetDBFolderPath(), "clash.yml"), false
}

func mergeClashTemplateYAML(base map[string]any, raw []byte, proxyNames []string) error {
	if strings.TrimSpace(string(raw)) == "" {
		return nil
	}

	var template map[string]any
	if err := yaml.Unmarshal(raw, &template); err != nil {
		return fmt.Errorf("parse YAML: %w", err)
	}
	if template == nil {
		return nil
	}

	for key, value := range template {
		switch key {
		case "proxies":
			// Proxy credentials and endpoints always come from the panel.
			continue
		case "rules":
			rules, ok := asAnySlice(value)
			if !ok {
				return fmt.Errorf("rules must be a YAML sequence")
			}
			mergeClashRules(base, rules)
		case "proxy-groups":
			groups, err := mergeTemplateProxyGroups(value, proxyNames)
			if err != nil {
				return err
			}
			base[key] = groups
		default:
			base[key] = value
		}
	}

	return nil
}

func mergeTemplateProxyGroups(value any, proxyNames []string) ([]any, error) {
	groups, ok := asAnySlice(value)
	if !ok {
		return nil, fmt.Errorf("proxy-groups must be a YAML sequence")
	}

	result := make([]any, 0, len(groups)+1)
	hasProxyGroup := false
	for i, item := range groups {
		group, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("proxy-groups[%d] must be a YAML mapping", i)
		}
		name, _ := group["name"].(string)
		if name == "PROXY" {
			hasProxyGroup = true
		}
		if manualProxies, hasProxies := group["proxies"]; hasProxies {
			if err := validateTemplateProxyNames(manualProxies, i); err != nil {
				return nil, err
			}
		} else if _, hasUse := group["use"]; !hasUse {
			group["proxies"] = append([]string(nil), proxyNames...)
		}
		result = append(result, group)
	}

	if !hasProxyGroup {
		result = append(result, map[string]any{
			"name":    "PROXY",
			"type":    "select",
			"proxies": append([]string(nil), proxyNames...),
		})
	}
	return result, nil
}

// validateTemplateProxyNames keeps an explicitly configured list untouched,
// but rejects structures Mihomo cannot interpret as proxy or group names.
// Names are not checked against the generated nodes here: a group may legally
// reference another group declared later in the same template.
func validateTemplateProxyNames(value any, groupIndex int) error {
	proxies, ok := asAnySlice(value)
	if !ok {
		return fmt.Errorf("proxy-groups[%d].proxies must be a YAML sequence", groupIndex)
	}
	for i, proxy := range proxies {
		name, ok := proxy.(string)
		if !ok || strings.TrimSpace(name) == "" {
			return fmt.Errorf("proxy-groups[%d].proxies[%d] must be a non-empty string", groupIndex, i)
		}
	}
	return nil
}
