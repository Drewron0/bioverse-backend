package b2b

import (
	"testing"

	"github.com/Drewron0/bioverse-backend/internal/platform/store"
)

func TestB2BRBACMatrix(t *testing.T) {
	tests := []struct {
		name            string
		role            store.B2bRole
		perm            store.B2bPermission
		accepted        bool
		canRead         bool
		canViewMembers  bool
		canGenReport    bool
		canServiceReq   bool
		canManageConfig bool
	}{
		{"corporate_admin/admin", store.B2bRoleCorporateAdmin, store.B2bPermissionAdmin, true, true, true, true, true, true},
		{"corporate_admin/view_only", store.B2bRoleCorporateAdmin, store.B2bPermissionViewOnly, true, true, true, false, false, false},
		{"esg_manager/edit", store.B2bRoleEsgManager, store.B2bPermissionEdit, true, true, true, true, true, false},
		{"finance/sign_off", store.B2bRoleFinance, store.B2bPermissionSignOff, true, true, false, false, true, false},
		{"external_auditor/view_only", store.B2bRoleExternalAuditor, store.B2bPermissionViewOnly, true, true, true, false, false, false},
		{"external_auditor/admin_override_blocked", store.B2bRoleExternalAuditor, store.B2bPermissionAdmin, true, true, true, false, false, false},
		{"viewer/view_only", store.B2bRoleViewer, store.B2bPermissionViewOnly, true, true, false, false, false, false},
		{"viewer/edit_override_blocked", store.B2bRoleViewer, store.B2bPermissionEdit, true, true, false, false, false, false},
		{"unaccepted_member", store.B2bRoleCorporateAdmin, store.B2bPermissionAdmin, false, false, false, false, false, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := &store.CompanyMembers{
				Role:       tc.role,
				Permission: tc.perm,
				IsAccepted: tc.accepted,
			}
			if got := CanReadB2BPortal(m); got != tc.canRead {
				t.Errorf("CanReadB2BPortal = %v, want %v", got, tc.canRead)
			}
			if got := CanViewB2BMembers(m); got != tc.canViewMembers {
				t.Errorf("CanViewB2BMembers = %v, want %v", got, tc.canViewMembers)
			}
			if got := CanGenerateESGReport(m); got != tc.canGenReport {
				t.Errorf("CanGenerateESGReport = %v, want %v", got, tc.canGenReport)
			}
			if got := CanCreateServiceRequest(m); got != tc.canServiceReq {
				t.Errorf("CanCreateServiceRequest = %v, want %v", got, tc.canServiceReq)
			}
			if got := CanManageCompanySettings(m); got != tc.canManageConfig {
				t.Errorf("CanManageCompanySettings = %v, want %v", got, tc.canManageConfig)
			}
		})
	}
}


func TestCanSignOffESGReport(t *testing.T) {
	if !CanSignOffESGReport(&store.CompanyMembers{Role: store.B2bRoleCorporateAdmin, Permission: store.B2bPermissionAdmin, IsAccepted: true}) {
		t.Errorf("expected corporate_admin/admin to sign off ESG report")
	}
	if !CanSignOffESGReport(&store.CompanyMembers{Role: store.B2bRoleEsgManager, Permission: store.B2bPermissionSignOff, IsAccepted: true}) {
		t.Errorf("expected esg_manager/sign_off to sign off ESG report")
	}
	if CanSignOffESGReport(&store.CompanyMembers{Role: store.B2bRoleExternalAuditor, Permission: store.B2bPermissionSignOff, IsAccepted: true}) {
		t.Errorf("external_auditor must remain read-only")
	}
	if CanSignOffESGReport(&store.CompanyMembers{Role: store.B2bRoleViewer, Permission: store.B2bPermissionViewOnly, IsAccepted: true}) {
		t.Errorf("viewer must not sign off ESG report")
	}
}
