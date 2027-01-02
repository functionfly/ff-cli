package commands

// Plan constants mirror the server-side plans package.
const (
	PlanFree            = "free"
	PlanStarter         = "starter"
	PlanPro             = "professional"
	PlanEnterprise      = "enterprise"
	PlanEnterpriseSLA   = "enterprise_sla"
	PlanAgentEnterprise = "agent_enterprise"
)

// VaultFeature identifies a gated vault capability.
type VaultFeature string

const (
	// Vault features
	VaultFeatureNamespaces  VaultFeature = "namespaces"
	VaultFeatureMFA         VaultFeature = "mfa"
	VaultFeatureBreakGlass  VaultFeature = "break_glass"
	VaultFeatureAuditExport VaultFeature = "audit_export"
	VaultFeatureIPAllowlist VaultFeature = "ip_allowlist"
	VaultFeatureExpiration  VaultFeature = "expiration"
	VaultFeatureRBAC        VaultFeature = "rbac"
	VaultFeatureShares      VaultFeature = "shares"
	VaultFeatureEscrow      VaultFeature = "escrow"
	VaultFeatureSIEM        VaultFeature = "siem_webhooks"
	VaultFeatureSSO         VaultFeature = "sso"
	VaultFeatureHAStatus    VaultFeature = "ha_status"
	VaultFeatureCacheStats  VaultFeature = "cache_stats"

	// Platform features
	FeatureCanary   VaultFeature = "canary_deployments"
	FeatureSchedule VaultFeature = "scheduled_executions"
	FeatureLiveLogs VaultFeature = "live_log_streaming"
)

// requireVaultPlan is kept for call-site compatibility but does not gate
// client-side. Plan entitlements are enforced authoritatively by the API; the
// CLI has no reliable plan value (login does not return one), so blocking
// locally would reject valid subscribers. Any denial comes back from the API
// with its own 402/403 message.
func requireVaultPlan(feature VaultFeature) error {
	_ = feature
	return nil
}

// planDisplayName returns a human-readable plan name.
func planDisplayName(plan string) string {
	switch plan {
	case PlanFree, "":
		return "Free"
	case PlanStarter:
		return "Starter"
	case PlanPro:
		return "Professional"
	case PlanEnterprise, PlanEnterpriseSLA:
		return "Enterprise"
	case PlanAgentEnterprise:
		return "Agent Enterprise"
	default:
		return plan
	}
}
