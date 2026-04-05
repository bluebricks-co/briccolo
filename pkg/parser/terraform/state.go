package terraform

import (
	"encoding/json"
	"fmt"

	"github.com/bluebricks-co/briccolo/pkg/parser"
)

type tfStateFile struct {
	Lineage   string            `json:"lineage"`
	Serial    int64             `json:"serial"`
	Resources []tfStateResource `json:"resources"`
}

type tfStateResource struct {
	Mode      string            `json:"mode"`
	Type      string            `json:"type"`
	Name      string            `json:"name"`
	Instances []tfStateInstance `json:"instances"`
}

type tfStateInstance struct {
	Attributes map[string]json.RawMessage `json:"attributes"`
}

// TerraformStateParser parses .tfstate JSON files.
type TerraformStateParser struct{}

func NewStateParser() *TerraformStateParser { return &TerraformStateParser{} }

func (p *TerraformStateParser) Extensions() []string { return []string{".tfstate"} }

func (p *TerraformStateParser) Parse(path string, content []byte) (*parser.ParseResult, error) {
	if len(content) == 0 {
		return &parser.ParseResult{}, nil
	}
	var state tfStateFile
	if err := json.Unmarshal(content, &state); err != nil {
		return nil, fmt.Errorf("json unmarshal tfstate %s: %w", path, err)
	}

	result := &parser.ParseResult{}
	for _, res := range state.Resources {
		if res.Mode != "managed" {
			continue
		}
		label := res.Type + "." + res.Name
		props := map[string]string{
			"resource_type": res.Type,
			"resource_name": res.Name,
			"lineage":       state.Lineage,
			"serial":        fmt.Sprintf("%d", state.Serial),
		}
		if len(res.Instances) > 0 {
			attrs := res.Instances[0].Attributes
			if raw, ok := attrs["id"]; ok {
				var s string
				if json.Unmarshal(raw, &s) == nil {
					props["resource_id"] = s
				}
			}
			if raw, ok := attrs["arn"]; ok {
				var s string
				if json.Unmarshal(raw, &s) == nil {
					props["resource_arn"] = s
				}
			}
		}
		result.Nodes = append(result.Nodes, parser.Node{
			ID:         path + ":" + label,
			Type:       parser.NodeTFStateResource,
			Label:      label,
			Properties: props,
			FilePath:   path,
		})
	}
	return result, nil
}
