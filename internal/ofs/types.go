package ofs

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// FactoryBundle holds a loaded Open Factory Spec (v0.2.0) repository tree.
type FactoryBundle struct {
	RootDir     string
	Factory     Factory
	Workers     map[string]*Worker
	Automations map[string]*Automation
	Runners     map[string]*Runner
	Webhooks    map[string]*Webhook
	Scorers     map[string]*Scorer
	Stages      map[string]*StageFile
	Skills      map[string]*Skill

	HasBenchmarks bool    // benchmarks/ exists; its content is not loaded
	LoadIssues    []Issue // problems found while reading files, reported by Validate
}

// Factory represents factory.yaml (OFS v0.2.0 §5.1).
type Factory struct {
	SchemaVersion  string                    `yaml:"schemaVersion"`
	Name           string                    `yaml:"name"`
	Description    string                    `yaml:"description,omitempty"`
	CodeForges     []string                  `yaml:"codeForges,omitempty"`
	Repositories   []Repository              `yaml:"repositories"`
	Secrets        []string                  `yaml:"secrets,omitempty"`
	MCPServers     map[string]MCPServerEntry `yaml:"mcpServers,omitempty"`
	Hooks          []HookSource              `yaml:"hooks,omitempty"`
	NetworkPolicy  *NetworkPolicy            `yaml:"networkPolicy,omitempty"`
	CloudProviders map[string]any            `yaml:"cloudProviders,omitempty"`
	Integrations   []Integration             `yaml:"integrations,omitempty"`
	Extends        any                       `yaml:"extends,omitempty"`
	WorkerDefaults *WorkerDefaults           `yaml:"workerDefaults,omitempty"`
	AgentDefaults  *WorkerDefaults           `yaml:"agentDefaults,omitempty"`
	ScorerDefaults *ScorerDefaults           `yaml:"scorerDefaults,omitempty"`
	Blueprint      *Blueprint                `yaml:"blueprint,omitempty"`
	XGhAw          map[string]any            `yaml:"x-gh-aw,omitempty"`
}

// Repository identifies a code repository connected to the factory.
type Repository struct {
	Owner     string `yaml:"owner,omitempty"`
	Name      string `yaml:"name,omitempty"`
	CodeForge string `yaml:"codeForge,omitempty"`
	URL       string `yaml:"url,omitempty"`
	Repo      string `yaml:"repo,omitempty"`
	Deferred  bool   `yaml:"deferred,omitempty"`
}

// Integration represents an external integration (slack, linear, jira, etc.).
type Integration struct {
	Type   string         `yaml:"type"`
	Config map[string]any `yaml:",inline"`
}

// HookSource declares an external hook configuration source (OFS §4).
type HookSource struct {
	Format     string      `yaml:"format"`
	Repository *Repository `yaml:"repository,omitempty"`
	Path       string      `yaml:"path,omitempty"`
	Strict     bool        `yaml:"strict,omitempty"`
	OnAsk      string      `yaml:"onAsk,omitempty"`
	AllowDefer bool        `yaml:"allowDeferred,omitempty"`
}

// NetworkPolicy declares outbound egress rules (OFS common.schema.json).
type NetworkPolicy struct {
	AllowedHosts []string `yaml:"allowedHosts,omitempty"`
	DeniedHosts  []string `yaml:"deniedHosts,omitempty"`
}

// MCPServerEntry declares a remote HTTP/HTTPS or stdio MCP server.
type MCPServerEntry struct {
	Command string            `yaml:"command,omitempty"`
	Args    []string          `yaml:"args,omitempty"`
	Env     map[string]string `yaml:"env,omitempty"`
	URL     string            `yaml:"url,omitempty"`
	Headers map[string]string `yaml:"headers,omitempty"`
	Allowed []string          `yaml:"allowed,omitempty"`
}

// HarnessConfig declares an agent harness, model, reasoning level, and auth.
type HarnessConfig struct {
	Type           string         `yaml:"type,omitempty"`
	Model          string         `yaml:"model,omitempty"`
	ReasoningLevel string         `yaml:"reasoningLevel,omitempty"`
	Auth           map[string]any `yaml:"auth,omitempty"` // nil inherits, empty clears
}

// UnmarshalYAML keeps `auth: null`, which clears inherited auth, distinct from an omitted auth.
func (h *HarnessConfig) UnmarshalYAML(n *yaml.Node) error {
	type plain HarnessConfig
	if err := n.Decode((*plain)(h)); err != nil {
		return err
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == "auth" && n.Content[i+1].Tag == "!!null" {
			h.Auth = map[string]any{}
		}
	}
	return nil
}

// WorkerDefaults defines factory-level execution defaults inherited by workers and automations.
type WorkerDefaults struct {
	Model         string                    `yaml:"model,omitempty"`
	Harness       *HarnessConfig            `yaml:"harness,omitempty"`
	Runner        string                    `yaml:"runner,omitempty"`
	Secrets       []string                  `yaml:"secrets,omitempty"`
	MCPServers    map[string]MCPServerEntry `yaml:"mcpServers,omitempty"`
	NetworkPolicy *NetworkPolicy            `yaml:"networkPolicy,omitempty"`
	Hooks         []HookSource              `yaml:"hooks,omitempty"`
	XGhAw         map[string]any            `yaml:"x-gh-aw,omitempty"`
}

// ScorerDefaults defines factory-level execution defaults inherited by scorers.
type ScorerDefaults struct {
	Model      string                    `yaml:"model,omitempty"`
	Harness    *HarnessConfig            `yaml:"harness,omitempty"`
	Runner     string                    `yaml:"runner,omitempty"`
	Secrets    []string                  `yaml:"secrets,omitempty"`
	MCPServers map[string]MCPServerEntry `yaml:"mcpServers,omitempty"`
	XGhAw      map[string]any            `yaml:"x-gh-aw,omitempty"`
}

// Blueprint defines a multi-stage workflow graph in factory.yaml (OFS §5.3).
type Blueprint struct {
	Extends any                        `yaml:"extends,omitempty"`
	Worker  string                     `yaml:"worker,omitempty"`
	Start   *BlueprintStart            `yaml:"start,omitempty"`
	Stages  map[string]*BlueprintStage `yaml:"stages,omitempty"`
}

// BlueprintStart declares the entry stage, or conditions that choose one.
type BlueprintStart struct {
	To BlueprintEdges `yaml:"to"`
}

// BlueprintStage is a leaf stage with a prompt, or a nested scope with its own stages.
type BlueprintStage struct {
	DisplayName string                     `yaml:"displayName,omitempty"`
	Description string                     `yaml:"description,omitempty"`
	Worker      string                     `yaml:"worker,omitempty"`
	Extends     any                        `yaml:"extends,omitempty"`
	Inputs      string                     `yaml:"inputs,omitempty"`
	Outputs     string                     `yaml:"outputs,omitempty"`
	Prompt      StagePrompt                `yaml:"prompt,omitempty"`
	Gates       map[string]*BlueprintGate  `yaml:"gates,omitempty"`
	To          BlueprintEdges             `yaml:"to,omitempty"`
	Start       *BlueprintStart            `yaml:"start,omitempty"`
	Stages      map[string]*BlueprintStage `yaml:"stages,omitempty"`
}

// StagePrompt is inline text or `{ file: <path> }`. The loader reads File into Text.
type StagePrompt struct {
	Text string
	File string
}

// UnmarshalYAML accepts both prompt forms.
func (p *StagePrompt) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return n.Decode(&p.Text)
	}
	var ref struct {
		File string `yaml:"file"`
	}
	if err := n.Decode(&ref); err != nil {
		return err
	}
	if ref.File == "" {
		return fmt.Errorf("line %d: prompt must be text or { file: <path> }", n.Line)
	}
	p.File = ref.File
	return nil
}

// BlueprintEdges lists a stage's transitions. `to: next` is one unconditional edge.
type BlueprintEdges []BlueprintEdge

// UnmarshalYAML accepts a stage name or a list of conditional edges.
func (e *BlueprintEdges) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		var stage string
		if err := n.Decode(&stage); err != nil {
			return err
		}
		*e = BlueprintEdges{{Stage: stage}}
		return nil
	}
	return n.Decode((*[]BlueprintEdge)(e))
}

// BlueprintGate represents a human approval/input checkpoint.
type BlueprintGate struct {
	When    string `yaml:"when,omitempty"`
	Prompt  string `yaml:"prompt,omitempty"`
	Outputs string `yaml:"outputs,omitempty"`
}

// BlueprintEdge represents a conditional natural-language transition.
type BlueprintEdge struct {
	Stage string `yaml:"stage"`
	When  string `yaml:"when,omitempty"`
}

// StageFile represents stages/<name>.md.
type StageFile struct {
	Name string
	Path string
	Body string
}

// Worker represents workers/<name>/worker.md (OFS §5.2).
type Worker struct {
	Slug          string                    `yaml:"-"`
	Path          string                    `yaml:"-"`
	Body          string                    `yaml:"-"`
	Skills        map[string]*Skill         `yaml:"-"`
	Extends       any                       `yaml:"extends,omitempty"`
	Params        any                       `yaml:"params,omitempty"`
	Description   string                    `yaml:"description,omitempty"`
	WorkerRole    string                    `yaml:"workerRole,omitempty"`
	SpawnableBy   []string                  `yaml:"spawnableBy,omitempty"`
	Model         string                    `yaml:"model,omitempty"`
	Harness       *HarnessConfig            `yaml:"harness,omitempty"`
	Runner        string                    `yaml:"runner,omitempty"`
	Secrets       []string                  `yaml:"secrets,omitempty"`
	MCPServers    map[string]MCPServerEntry `yaml:"mcpServers,omitempty"`
	RequiredRepos []Repository              `yaml:"requiredRepos,omitempty"`
	Hooks         []HookSource              `yaml:"hooks,omitempty"`
	NetworkPolicy *NetworkPolicy            `yaml:"networkPolicy,omitempty"`
	XGhAw         map[string]any            `yaml:"x-gh-aw,omitempty"`
}

// Automation represents automations/<name>/automation.md (OFS §5.4).
type Automation struct {
	Slug          string                    `yaml:"-"`
	Path          string                    `yaml:"-"`
	Body          string                    `yaml:"-"`
	Extends       any                       `yaml:"extends,omitempty"`
	DisplayName   string                    `yaml:"displayName,omitempty"`
	Enabled       *bool                     `yaml:"enabled,omitempty"`
	Worker        string                    `yaml:"worker,omitempty"`
	Stage         string                    `yaml:"stage,omitempty"`
	Model         string                    `yaml:"model,omitempty"`
	Harness       *HarnessConfig            `yaml:"harness,omitempty"`
	Runner        string                    `yaml:"runner,omitempty"`
	Secrets       []string                  `yaml:"secrets,omitempty"`
	MCPServers    map[string]MCPServerEntry `yaml:"mcpServers,omitempty"`
	RequiredRepos []Repository              `yaml:"requiredRepos,omitempty"`
	Triggers      []Trigger                 `yaml:"triggers,omitempty"`
	XTarget       string                    `yaml:"x-target,omitempty"` // names what runs this instead of gh-aw
	XGhAw         map[string]any            `yaml:"x-gh-aw,omitempty"`
}

// Trigger represents one event/schedule/webhook trigger on an automation.
type Trigger struct {
	Provider string          `yaml:"provider"`
	Event    string          `yaml:"event"`
	Filter   map[string]any  `yaml:"filter,omitempty"`
	Schedule *InlineSchedule `yaml:"schedule,omitempty"`
}

// InlineSchedule defines a cron schedule for provider=schedule, event=cron_fired.
type InlineSchedule struct {
	Name     string `yaml:"name,omitempty"`
	Cron     string `yaml:"cron"`
	Timezone string `yaml:"timezone,omitempty"`
}

// Runner represents runners/<name>.yaml (OFS §5.5).
type Runner struct {
	Slug          string         `yaml:"-"`
	Path          string         `yaml:"-"`
	Extends       any            `yaml:"extends,omitempty"`
	Description   string         `yaml:"description,omitempty"`
	Platform      Platform       `yaml:"platform,omitempty"`
	SetupCommands []string       `yaml:"setupCommands,omitempty"`
	InstanceShape map[string]any `yaml:"instanceShape,omitempty"`
	Capabilities  map[string]any `yaml:"capabilities,omitempty"`
	XGhAw         map[string]any `yaml:"x-gh-aw,omitempty"`
}

// Platform selects the runner's OS, architecture, and OS-specific image or version.
type Platform struct {
	OS    string         `yaml:"os,omitempty"` // linux (default), macos, windows
	Arch  string         `yaml:"arch,omitempty"`
	Linux map[string]any `yaml:"linux,omitempty"`
	Mac   map[string]any `yaml:"mac,omitempty"`
}

// Webhook represents webhooks/<name>.yaml (OFS §5.6).
type Webhook struct {
	Slug             string `yaml:"-"`
	Path             string `yaml:"-"`
	AuthMode         string `yaml:"authMode,omitempty"`
	SignatureScheme  string `yaml:"signatureScheme,omitempty"`
	SecretName       string `yaml:"secretName"`
	DeliveryIDHeader string `yaml:"deliveryIdHeader,omitempty"`
	Enabled          *bool  `yaml:"enabled,omitempty"`
}

// Scorer represents scorers/<slug>/scorer.md (OFS §5.7).
type Scorer struct {
	Slug         string                    `yaml:"-"`
	Path         string                    `yaml:"-"`
	Body         string                    `yaml:"-"`
	Extends      any                       `yaml:"extends,omitempty"`
	Name         string                    `yaml:"name"`
	Description  string                    `yaml:"description,omitempty"`
	Workers      []string                  `yaml:"workers,omitempty"`
	Stages       []string                  `yaml:"stages,omitempty"`
	ScopeMode    string                    `yaml:"scopeMode,omitempty"`
	Output       string                    `yaml:"output,omitempty"`
	Labels       []ScorerLabel             `yaml:"labels,omitempty"`
	PassingScore *float64                  `yaml:"passingScore,omitempty"`
	SamplingRate *float64                  `yaml:"samplingRate,omitempty"`
	Model        string                    `yaml:"model,omitempty"`
	Runner       string                    `yaml:"runner,omitempty"`
	Secrets      []string                  `yaml:"secrets,omitempty"`
	MCPServers   map[string]MCPServerEntry `yaml:"mcpServers,omitempty"`
	XTarget      string                    `yaml:"x-target,omitempty"` // names what runs this instead of gh-aw
	XGhAw        map[string]any            `yaml:"x-gh-aw,omitempty"`
}

// ScorerLabel is one classification a scorer can return.
type ScorerLabel struct {
	Value       string  `yaml:"value"`
	Score       float64 `yaml:"score"`
	Description string  `yaml:"description,omitempty"`
}

// Skill represents an Agent Skill (SKILL.md).
type Skill struct {
	Name        string   `yaml:"name"`
	Description string   `yaml:"description,omitempty"`
	Path        string   `yaml:"-"`
	Body        string   `yaml:"-"`
	OtherFiles  []string `yaml:"-"` // files next to SKILL.md, relative to it
}

// EffectiveConfig holds the §4-resolved execution settings for an automation or scorer.
type EffectiveConfig struct {
	Worker        *Worker
	Runner        *Runner
	Model         string
	Harness       *HarnessConfig
	Secrets       []string
	RequiredRepos []Repository
	MCPServers    map[string]MCPServerEntry
	NetworkPolicy *NetworkPolicy
	Hooks         []HookSource
	Skills        []*Skill
	XGhAw         map[string]any
}
