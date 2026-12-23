package ofs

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
	XGhAw          *GhAwExtension            `yaml:"x-gh-aw,omitempty"`
}

// Repository identifies a code repository connected to the factory.
type Repository struct {
	Owner     string `yaml:"owner,omitempty"`
	Name      string `yaml:"name,omitempty"`
	CodeForge string `yaml:"codeForge,omitempty"`
	URL       string `yaml:"url,omitempty"`
	Repo      string `yaml:"repo,omitempty"`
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
	Auth           map[string]any `yaml:"auth,omitempty"`
	XGhAw          *GhAwExtension `yaml:"x-gh-aw,omitempty"`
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
	XGhAw         *GhAwExtension            `yaml:"x-gh-aw,omitempty"`
}

// ScorerDefaults defines factory-level execution defaults inherited by scorers.
type ScorerDefaults struct {
	Model      string                    `yaml:"model,omitempty"`
	Harness    *HarnessConfig            `yaml:"harness,omitempty"`
	Runner     string                    `yaml:"runner,omitempty"`
	Secrets    []string                  `yaml:"secrets,omitempty"`
	MCPServers map[string]MCPServerEntry `yaml:"mcpServers,omitempty"`
	XGhAw      *GhAwExtension            `yaml:"x-gh-aw,omitempty"`
}

// Blueprint defines a multi-stage workflow graph in factory.yaml (OFS §5.3).
type Blueprint struct {
	Worker string                     `yaml:"worker,omitempty"`
	Start  *BlueprintStart            `yaml:"start,omitempty"`
	Stages map[string]*BlueprintStage `yaml:"stages,omitempty"`
}

// BlueprintStart declares the entry stage.
type BlueprintStart struct {
	To string `yaml:"to"`
}

// BlueprintStage represents one station in a Blueprint.
type BlueprintStage struct {
	Worker  string                    `yaml:"worker,omitempty"`
	Inputs  string                    `yaml:"inputs,omitempty"`
	Outputs string                    `yaml:"outputs,omitempty"`
	Prompt  string                    `yaml:"prompt,omitempty"`
	Gates   map[string]*BlueprintGate `yaml:"gates,omitempty"`
	To      any                       `yaml:"to,omitempty"` // string or []BlueprintEdge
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
	XGhAw         *GhAwExtension            `yaml:"x-gh-aw,omitempty"`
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
	XGhAw         *GhAwExtension            `yaml:"x-gh-aw,omitempty"`
}

// Trigger represents one event/schedule/webhook trigger on an automation.
type Trigger struct {
	Provider string          `yaml:"provider"`
	Event    string          `yaml:"event"`
	Filter   map[string]any  `yaml:"filter,omitempty"`
	Schedule *InlineSchedule `yaml:"schedule,omitempty"`
	XGhAw    *GhAwExtension  `yaml:"x-gh-aw,omitempty"`
}

// InlineSchedule defines a cron schedule for provider=schedule, event=cron_fired.
type InlineSchedule struct {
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
	XGhAw         *GhAwExtension `yaml:"x-gh-aw,omitempty"`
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
	Labels       []string                  `yaml:"labels,omitempty"`
	PassingScore *float64                  `yaml:"passingScore,omitempty"`
	SamplingRate *float64                  `yaml:"samplingRate,omitempty"`
	Model        string                    `yaml:"model,omitempty"`
	Runner       string                    `yaml:"runner,omitempty"`
	Secrets      []string                  `yaml:"secrets,omitempty"`
	MCPServers   map[string]MCPServerEntry `yaml:"mcpServers,omitempty"`
	XGhAw        *GhAwExtension            `yaml:"x-gh-aw,omitempty"`
}

// Skill represents an Agent Skill (SKILL.md).
type Skill struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description,omitempty"`
	Path        string `yaml:"-"`
	Body        string `yaml:"-"`
}

// GhAwExtension holds optional gh-aw-specific extensions under the OFS-valid `x-gh-aw:` key.
type GhAwExtension struct {
	Environment    map[string]any    `yaml:"environment,omitempty"`
	Permissions    map[string]string `yaml:"permissions,omitempty"`
	TimeoutMinutes *int              `yaml:"timeout-minutes,omitempty"`
	MaxAICredits   *int              `yaml:"max-ai-credits,omitempty"`
	Concurrency    map[string]any    `yaml:"concurrency,omitempty"`
	Imports        []any             `yaml:"imports,omitempty"`
	PreSteps       []map[string]any  `yaml:"pre-steps,omitempty"`
	SafeOutputs    map[string]any    `yaml:"safe-outputs,omitempty"`
	Tools          map[string]any    `yaml:"tools,omitempty"`
	Engine         map[string]any    `yaml:"engine,omitempty"`
	Jobs           map[string]any    `yaml:"jobs,omitempty"`
	RunsOn         string            `yaml:"runs-on,omitempty"`
	ForkGuard      *bool             `yaml:"fork-guard,omitempty"`
	ProtectedFiles []string          `yaml:"protected-files,omitempty"`
	If             string            `yaml:"if,omitempty"`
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
	Skills        []*Skill
	XGhAw         *GhAwExtension
}
