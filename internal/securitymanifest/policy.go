package securitymanifest

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

var (
	ErrInvalidPolicy     = errors.New("invalid security policy")
	ErrMissingPolicyRule = errors.New("policy must have at least one rule")
	ErrEmptyPolicyRules  = errors.New("policy rules cannot be empty")
)

func ParsePolicyYAML(data []byte) (*SecurityPolicy, error) {
	var policy SecurityPolicy
	if err := yaml.Unmarshal(data, &policy); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidPolicy, err)
	}

	if err := ValidatePolicy(&policy); err != nil {
		return nil, err
	}

	return &policy, nil
}

func ParsePolicyJSON(data []byte) (*SecurityPolicy, error) {
	var policy SecurityPolicy
	if err := json.Unmarshal(data, &policy); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidPolicy, err)
	}

	if err := ValidatePolicy(&policy); err != nil {
		return nil, err
	}

	return &policy, nil
}

func ParsePolicyFromFile(path string) (*SecurityPolicy, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read policy file: %w", err)
	}

	ext := filepath.Ext(path)
	switch ext {
	case ".yaml", ".yml":
		return ParsePolicyYAML(data)
	case ".json":
		return ParsePolicyJSON(data)
	case ".ffpolicy":
		if looksLikeJSON(data) {
			return ParsePolicyJSON(data)
		}
		return ParsePolicyYAML(data)
	default:
		if looksLikeJSON(data) {
			return ParsePolicyJSON(data)
		}
		return ParsePolicyYAML(data)
	}
}

func ValidatePolicy(p *SecurityPolicy) error {
	if p.Version == "" {
		return fmt.Errorf("%w: version is required", ErrInvalidPolicy)
	}

	if len(p.Rules) == 0 {
		return fmt.Errorf("%w", ErrEmptyPolicyRules)
	}

	for i, rule := range p.Rules {
		if err := validatePolicyRule(i, &rule); err != nil {
			return err
		}
	}

	return nil
}

func validatePolicyRule(idx int, rule *PolicyRule) error {
	if rule.Kind == "" {
		return fmt.Errorf("%w: rule %d has no kind", ErrInvalidPolicy, idx)
	}

	switch rule.Kind {
	case RuleKindDeny:
		if rule.Deny == nil {
			return fmt.Errorf("%w: deny rule %d has no deny configuration", ErrInvalidPolicy, idx)
		}
	case RuleKindAllow:
		if rule.Allow == nil {
			return fmt.Errorf("%w: allow rule %d has no allow configuration", ErrInvalidPolicy, idx)
		}
	case RuleKindRequire:
		if rule.Require == nil {
			return fmt.Errorf("%w: require rule %d has no require configuration", ErrInvalidPolicy, idx)
		}
	default:
		return fmt.Errorf("%w: unknown rule kind %s at rule %d", ErrInvalidPolicy, rule.Kind, idx)
	}

	return nil
}

func WritePolicyYAML(path string, p *SecurityPolicy) error {
	data, err := yaml.Marshal(p)
	if err != nil {
		return fmt.Errorf("failed to marshal policy YAML: %w", err)
	}

	if err := os.WriteFile(path, data, 0644); err != nil {
		return fmt.Errorf("failed to write policy file: %w", err)
	}

	return nil
}

func WritePolicyJSON(path string, p *SecurityPolicy) error {
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal policy JSON: %w", err)
	}

	if err := os.WriteFile(path, data, 0644); err != nil {
		return fmt.Errorf("failed to write policy file: %w", err)
	}

	return nil
}

type PolicyEvaluationOptions struct {
	FailOnDeny           bool
	FailOnRequire        bool
	FailOnWarning        bool
	IgnoreWarnings       bool
	AllowedPublishers    []string
	AllowedArtifactTypes []ArtifactType
}

func NewPolicyEvaluationOptions() *PolicyEvaluationOptions {
	return &PolicyEvaluationOptions{
		FailOnDeny:    true,
		FailOnRequire: true,
	}
}

type PolicyEvaluationResult struct {
	Allowed           bool
	DenyViolations    []PolicyViolation
	RequireViolations []PolicyViolation
	Warnings          []string
	Metadata          map[string]interface{}
}

func (p *SecurityPolicy) EvaluateManifest(sm *SecurityManifest, opts *PolicyEvaluationOptions) *PolicyEvaluationResult {
	if opts == nil {
		opts = NewPolicyEvaluationOptions()
	}

	result := &PolicyEvaluationResult{
		Allowed:  true,
		Metadata: make(map[string]interface{}),
	}

	denyViolations := make([]PolicyViolation, 0)
	requireViolations := make([]PolicyViolation, 0)
	warnings := make([]string, 0)

	if len(opts.AllowedPublishers) > 0 {
		publisherID := sm.GetPublisherID()
		allowed := false
		for _, allowedPub := range opts.AllowedPublishers {
			if publisherID == allowedPub {
				allowed = true
				break
			}
		}
		if !allowed && publisherID != "" {
			result.Allowed = false
			denyViolations = append(denyViolations, PolicyViolation{
				Rule:        "publisher_allowlist",
				Kind:        RuleKindDeny,
				Description: fmt.Sprintf("publisher %s not in allowed list", publisherID),
				Severity:    SeverityHigh,
			})
		}
	}

	if len(opts.AllowedArtifactTypes) > 0 {
		artifactTypes := sm.GetArtifactTypes()
		allowed := false
		for _, artType := range artifactTypes {
			for _, allowedType := range opts.AllowedArtifactTypes {
				if artType == allowedType {
					allowed = true
					break
				}
			}
			if allowed {
				break
			}
		}
		if !allowed && len(artifactTypes) > 0 {
			result.Allowed = false
			denyViolations = append(denyViolations, PolicyViolation{
				Rule:        "artifact_type_allowlist",
				Kind:        RuleKindDeny,
				Description: fmt.Sprintf("artifact types %v not in allowed list", artifactTypes),
				Severity:    SeverityMedium,
			})
		}
	}

	allViolations := p.Evaluate(sm)

	for _, v := range allViolations {
		switch v.Kind {
		case RuleKindDeny:
			denyViolations = append(denyViolations, v)
		case RuleKindRequire:
			requireViolations = append(requireViolations, v)
		}
	}

	result.DenyViolations = denyViolations
	result.RequireViolations = requireViolations
	result.Warnings = warnings

	if len(denyViolations) > 0 && opts.FailOnDeny {
		result.Allowed = false
	}

	if len(requireViolations) > 0 && opts.FailOnRequire {
		result.Allowed = false
	}

	return result
}

func (p *SecurityPolicy) IsSignedBy(publisherID string) bool {
	for _, rule := range p.Rules {
		if rule.Kind == RuleKindRequire && rule.Require != nil {
			if rule.Require.PublisherVerified {
				return true
			}
		}
	}
	return false
}

func (p *SecurityPolicy) GetMinIsolationLevel() IsolationLevel {
	for _, rule := range p.Rules {
		if rule.Kind == RuleKindRequire && rule.Require != nil {
			if rule.Require.MinIsolationLevel != "" {
				return IsolationLevel(rule.Require.MinIsolationLevel)
			}
		}
	}
	return IsolationLevelNone
}

func (p *SecurityPolicy) GetMaxRiskLevel() RiskLevel {
	for _, rule := range p.Rules {
		if rule.Kind == RuleKindRequire && rule.Require != nil {
			if rule.Require.MaxRiskLevel != "" {
				return RiskLevel(rule.Require.MaxRiskLevel)
			}
		}
	}
	return RiskLevelCritical
}

func (p *SecurityPolicy) RequiresVulnerabilityScan() bool {
	for _, rule := range p.Rules {
		if rule.Kind == RuleKindRequire && rule.Require != nil {
			if rule.Require.VulnerabilityScan {
				return true
			}
		}
	}
	return false
}

func (p *SecurityPolicy) RequiresAuditLogs() bool {
	for _, rule := range p.Rules {
		if rule.Kind == RuleKindRequire && rule.Require != nil {
			if rule.Require.AuditLogs {
				return true
			}
		}
	}
	return false
}

func (p *SecurityPolicy) DeniesUnsignedPackages() bool {
	for _, rule := range p.Rules {
		if rule.Kind == RuleKindDeny && rule.Deny != nil {
			if rule.Deny.UnsignedPackages {
				return true
			}
		}
	}
	return false
}

func (p *SecurityPolicy) DeniesNetworkAccess() bool {
	for _, rule := range p.Rules {
		if rule.Kind == RuleKindDeny && rule.Deny != nil {
			if rule.Deny.NetworkAccess {
				return true
			}
		}
	}
	return false
}

func (p *SecurityPolicy) DeniesFilesystemWriteAccess() bool {
	for _, rule := range p.Rules {
		if rule.Kind == RuleKindDeny && rule.Deny != nil {
			if rule.Deny.FilesystemWriteAccess {
				return true
			}
		}
	}
	return false
}

func (p *SecurityPolicy) DeniesSecretsAccess() bool {
	for _, rule := range p.Rules {
		if rule.Kind == RuleKindDeny && rule.Deny != nil {
			if rule.Deny.SecretsAccess {
				return true
			}
		}
	}
	return false
}
