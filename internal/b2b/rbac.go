package b2b

import "github.com/Drewron0/bioverse-backend/internal/platform/store"

// isReadOnlyMember returns true if the corporate member is strictly read-only.
func isReadOnlyMember(m *store.CompanyMembers) bool {
	if m == nil || !m.IsAccepted {
		return true
	}
	if m.Role == store.B2bRoleExternalAuditor || m.Role == store.B2bRoleViewer {
		return true
	}
	return m.Permission == store.B2bPermissionViewOnly
}

// CanReadB2BPortal allows any accepted corporate member (including external auditors and viewers) to read tenant data.
func CanReadB2BPortal(m *store.CompanyMembers) bool {
	if m == nil || !m.IsAccepted {
		return false
	}
	switch m.Role {
	case store.B2bRoleCorporateAdmin,
		store.B2bRoleEsgManager,
		store.B2bRoleFinance,
		store.B2bRoleExternalAuditor,
		store.B2bRoleViewer:
		return true
	default:
		return false
	}
}

// CanViewB2BMembers permits corporate_admin, esg_manager, and external_auditor to inspect company team & auditor roles.
func CanViewB2BMembers(m *store.CompanyMembers) bool {
	if !CanReadB2BPortal(m) {
		return false
	}
	switch m.Role {
	case store.B2bRoleCorporateAdmin, store.B2bRoleEsgManager, store.B2bRoleExternalAuditor:
		return true
	default:
		return m.Permission == store.B2bPermissionAdmin
	}
}

// CanGenerateESGReport permits corporate_admin and esg_manager with non-read-only permission to generate ESG reports.
func CanGenerateESGReport(m *store.CompanyMembers) bool {
	if isReadOnlyMember(m) {
		return false
	}
	return m.Role == store.B2bRoleCorporateAdmin || m.Role == store.B2bRoleEsgManager
}

// CanCreateServiceRequest permits corporate_admin, esg_manager, and finance with non-read-only permission to request field services.
func CanCreateServiceRequest(m *store.CompanyMembers) bool {
	if isReadOnlyMember(m) {
		return false
	}
	return m.Role == store.B2bRoleCorporateAdmin ||
		m.Role == store.B2bRoleEsgManager ||
		m.Role == store.B2bRoleFinance
}

// CanManageCompanySettings permits only corporate_admin with non-read-only permission to modify settings or invite members.
func CanManageCompanySettings(m *store.CompanyMembers) bool {
	if isReadOnlyMember(m) {
		return false
	}
	return m.Role == store.B2bRoleCorporateAdmin && (m.Permission == store.B2bPermissionAdmin || m.Permission == store.B2bPermissionEdit)
}


// CanSignOffESGReport permits corporate_admin or esg_manager with sign_off/admin permission to update report audit status.
func CanSignOffESGReport(m *store.CompanyMembers) bool {
	if isReadOnlyMember(m) {
		return false
	}
	if m.Role != store.B2bRoleCorporateAdmin && m.Role != store.B2bRoleEsgManager {
		return false
	}
	return m.Permission == store.B2bPermissionSignOff || m.Permission == store.B2bPermissionAdmin
}
