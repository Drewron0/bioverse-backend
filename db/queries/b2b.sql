-- name: CreateCompany :one
INSERT INTO companies (
    id, legal_name, idx_ojk_ticker, vector_logo_url, pic_name,
    work_email, contact_phone, mandatory_framework, biodiversity_standard,
    reporting_frequency, annual_fragment_target, default_plaque_inscription_text
) VALUES (
    $1, $2, $3, $4, $5,
    $6, $7, $8, $9,
    $10, $11, $12
) RETURNING *;

-- name: GetCompanyByID :one
SELECT * FROM companies
WHERE id = $1
LIMIT 1;

-- name: ListCompanies :many
SELECT * FROM companies
ORDER BY legal_name ASC;

-- name: CreateCompanyMember :one
INSERT INTO company_members (
    id, company_id, user_id, invited_email, full_name, role, permission, is_accepted
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8
) RETURNING *;

-- name: ListCompanyMembers :many
SELECT * FROM company_members
WHERE company_id = $1
ORDER BY role ASC, full_name ASC;

-- name: LinkCompanyMemberUserByEmail :exec
UPDATE company_members
SET user_id = $2
WHERE invited_email ILIKE $1 AND user_id IS NULL;

-- name: ListActiveB2BPackages :many
SELECT * FROM b2b_packages
WHERE is_active = true
ORDER BY price_amount ASC;

-- name: CreateB2BContract :one
INSERT INTO b2b_contracts (
    id, company_id, package_id, created_by_member_id, status,
    currency_code, contract_value, start_date, end_date, auto_renew
) VALUES (
    $1, $2, $3, $4, $5,
    $6, $7, $8, $9, $10
) RETURNING *;

-- name: ListContractsByCompanyID :many
SELECT bc.*, bp.name AS package_name
FROM b2b_contracts bc
JOIN b2b_packages bp ON bc.package_id = bp.id
WHERE bc.company_id = $1
ORDER BY bc.start_date DESC;

-- name: CreateSponsoredAdoptionQuota :one
INSERT INTO sponsored_adoption_quotas (
    id, company_id, contract_id, project_id, total_quota, used_quota
) VALUES (
    $1, $2, $3, $4, $5, 0
) RETURNING *;

-- name: GetSponsoredAdoptionQuota :one
SELECT * FROM sponsored_adoption_quotas
WHERE id = $1
LIMIT 1;

-- name: ClaimSponsoredQuota :one
UPDATE sponsored_adoption_quotas
SET used_quota = used_quota + 1
WHERE id = $1 AND (total_quota - used_quota) >= 1
RETURNING *;

-- name: CreateESGBiodiversityMetric :one
INSERT INTO esg_biodiversity_metrics (
    id, company_id, fiscal_year, fiscal_quarter, indicator_name,
    unit, baseline_value, current_value, target_value, variance_percentage, status
) VALUES (
    $1, $2, $3, $4, $5,
    $6, $7, $8, $9, $10, $11
) RETURNING *;

-- name: ListESGMetricsByCompany :many
SELECT * FROM esg_biodiversity_metrics
WHERE company_id = $1 AND fiscal_year = $2
ORDER BY fiscal_quarter DESC, indicator_name ASC;

-- name: CreateESGAuditReport :one
INSERT INTO esg_audit_reports (
    id, company_id, generated_by_member_id, title, fiscal_year, fiscal_quarter,
    reporting_period_label, pojk51_readiness_pct, gri_criteria_met, assurance_grade,
    chapter_pdf_url, raw_dataset_csv_url, auditor_status
) VALUES (
    $1, $2, $3, $4, $5, $6,
    $7, $8, $9, $10,
    $11, $12, $13
) RETURNING *;

-- name: ListESGAuditReportsByCompany :many
SELECT * FROM esg_audit_reports
WHERE company_id = $1
ORDER BY fiscal_year DESC, fiscal_quarter DESC;

-- name: GetCompanyMemberByUserID :one
SELECT * FROM company_members
WHERE user_id = $1 AND is_accepted = true
LIMIT 1;

-- name: GetCompanyDashboardSummary :one
SELECT 
    c.id AS company_id,
    c.legal_name,
    c.annual_fragment_target,
    COALESCE(SUM(saq.total_quota), 0)::int AS total_sponsored_quota,
    COALESCE(SUM(saq.used_quota), 0)::int AS used_sponsored_quota
FROM companies c
LEFT JOIN sponsored_adoption_quotas saq ON c.id = saq.company_id
WHERE c.id = $1
GROUP BY c.id, c.legal_name, c.annual_fragment_target;


-- name: GetCompanySROIAggregates :one
SELECT
    c.id AS company_id,
    c.target_sroi_ratio,
    c.baseline_survival_benchmark,
    COALESCE((SELECT SUM(bc.contract_value) FROM b2b_contracts bc WHERE bc.company_id = c.id AND bc.status = 'active'), 0)::numeric AS total_investment_usd,
    COALESCE((SELECT SUM(sf.fragments_planted) FROM spider_frames sf WHERE sf.company_id = c.id), 0)::int AS frames_fragments_planted,
    COALESCE((SELECT COUNT(*) FROM spider_frames sf WHERE sf.company_id = c.id AND sf.is_active = true), 0)::int AS active_frames_count,
    COALESCE((SELECT SUM(saq.used_quota) FROM sponsored_adoption_quotas saq WHERE saq.company_id = c.id), 0)::int AS used_sponsored_quota
FROM companies c
WHERE c.id = $1;

-- name: ListAllESGMetricsByCompany :many
SELECT * FROM esg_biodiversity_metrics
WHERE company_id = $1
ORDER BY fiscal_year DESC, fiscal_quarter DESC, indicator_name ASC;

-- name: GetESGAuditReportByID :one
SELECT * FROM esg_audit_reports
WHERE id = $1 AND company_id = $2
LIMIT 1;

-- name: ListMediaEvidencesByCompanyID :many
SELECT DISTINCT me.*
FROM media_evidences me
LEFT JOIN spider_frames sf ON me.spider_frame_id = sf.id
WHERE me.company_id = $1 OR sf.company_id = $1
ORDER BY me.captured_at DESC
LIMIT $2 OFFSET $3;

-- name: ListSpiderFramesByCompanyID :many
SELECT * FROM spider_frames
WHERE company_id = $1
ORDER BY frame_code ASC;

-- name: ListCorporatePRAssetsByCompanyID :many
SELECT * FROM corporate_pr_assets
WHERE company_id = $1
ORDER BY created_at DESC;

-- name: CreateFieldServiceRequest :one
INSERT INTO field_service_requests (
    id, company_id, spider_frame_id, requested_by_member_id,
    request_type, status, agreed_fee_idr, scheduled_date
) VALUES (
    $1, $2, $3, $4,
    $5, $6, $7, $8
) RETURNING *;

-- name: ListFieldServiceRequestsByCompanyID :many
SELECT * FROM field_service_requests
WHERE company_id = $1
ORDER BY created_at DESC
LIMIT $2 OFFSET $3;

-- name: CompleteFieldServiceRequest :one
UPDATE field_service_requests
SET status = 'completed',
    assigned_operator_id = COALESCE(sqlc.narg('assigned_operator_id'), assigned_operator_id),
    result_media_url = COALESCE(sqlc.narg('result_media_url'), result_media_url),
    completed_at = NOW()
WHERE id = $1
RETURNING *;

-- name: UpdateSpiderFrameCleaningStatus :exec
UPDATE spider_frames
SET last_cleaned_at = CURRENT_DATE,
    next_maintenance_at = (CURRENT_DATE + INTERVAL '30 days')::date,
    biofouling_status = 'clean'
WHERE id = $1;

-- name: UpdateCompanySettings :one
UPDATE companies
SET mandatory_framework = COALESCE(sqlc.narg('mandatory_framework'), mandatory_framework),
    biodiversity_standard = COALESCE(sqlc.narg('biodiversity_standard'), biodiversity_standard),
    reporting_frequency = COALESCE(sqlc.narg('reporting_frequency'), reporting_frequency),
    export_format = COALESCE(sqlc.narg('export_format'), export_format),
    external_auditor_direct_access = COALESCE(sqlc.narg('external_auditor_direct_access'), external_auditor_direct_access),
    annual_fragment_target = COALESCE(sqlc.narg('annual_fragment_target'), annual_fragment_target),
    target_sroi_ratio = COALESCE(sqlc.narg('target_sroi_ratio'), target_sroi_ratio),
    default_plaque_inscription_text = COALESCE(sqlc.narg('default_plaque_inscription_text'), default_plaque_inscription_text),
    public_transparency_feed_enabled = COALESCE(sqlc.narg('public_transparency_feed_enabled'), public_transparency_feed_enabled),
    send_monthly_cleaning_cert = COALESCE(sqlc.narg('send_monthly_cleaning_cert'), send_monthly_cleaning_cert)
WHERE id = $1
RETURNING *;


-- name: CreateB2BPackage :one
INSERT INTO b2b_packages (
    id, sku_code, name, package_type, currency_code, price_amount,
    spider_frames_count, coral_fragments_count, tree_seedlings_count,
    includes_plaque, includes_dashboard, is_active
) VALUES (
    $1, $2, $3, $4, $5, $6,
    $7, $8, $9,
    $10, $11, $12
) RETURNING *;

-- name: UpdateB2BContractStatus :one
UPDATE b2b_contracts
SET status = $2
WHERE id = $1
RETURNING *;


-- name: CreateB2BSponsorshipInvoice :one
INSERT INTO b2b_sponsorship_invoices (
    id, invoice_number, company_id, contract_id, created_by_member_id,
    sponsored_frames_count, sponsored_fragments_count, currency_code,
    total_amount, settlement_currency_code, settlement_amount, fx_rate_snapshot,
    payment_method, payment_provider, status, external_gateway_ref,
    invoice_pdf_url, payment_proof_url, due_date
) VALUES (
    $1, $2, $3, $4, $5,
    $6, $7, $8,
    $9, $10, $11, $12,
    $13, $14, $15, $16,
    $17, $18, $19
) RETURNING *;

-- name: ListB2BSponsorshipInvoicesByCompany :many
SELECT * FROM b2b_sponsorship_invoices
WHERE company_id = $1
ORDER BY created_at DESC;

-- name: MarkB2BInvoicePaid :one
UPDATE b2b_sponsorship_invoices
SET status = 'paid',
    payment_proof_url = COALESCE(sqlc.narg('payment_proof_url'), payment_proof_url),
    external_gateway_ref = COALESCE(sqlc.narg('external_gateway_ref'), external_gateway_ref),
    paid_at = NOW()
WHERE id = $1
RETURNING *;

-- name: LinkSpiderFrameToCompanyInvoice :exec
UPDATE spider_frames
SET company_id = $2,
    sponsorship_invoice_id = $3
WHERE id = $1 AND (company_id IS NULL OR company_id = $2);


-- name: CreateCorporatePRAsset :one
INSERT INTO corporate_pr_assets (
    id, company_id, spider_frame_id, asset_category, title, file_format, file_url
) VALUES (
    $1, $2, $3, $4, $5, $6, $7
) RETURNING *;

-- name: UpdateSpiderFramePlaque :one
UPDATE spider_frames
SET plaque_inscription_text = COALESCE(sqlc.narg('plaque_inscription_text'), plaque_inscription_text),
    plaque_material = COALESCE(sqlc.narg('plaque_material'), plaque_material),
    plaque_dimensions = COALESCE(sqlc.narg('plaque_dimensions'), plaque_dimensions),
    plaque_3d_preview_url = COALESCE(sqlc.narg('plaque_3d_preview_url'), plaque_3d_preview_url)
WHERE id = $1 AND company_id = $2
RETURNING *;

-- name: UpdateESGAuditReportStatus :one
UPDATE esg_audit_reports
SET auditor_status = $2,
    visual_annex_zip_url = COALESCE(sqlc.narg('visual_annex_zip_url'), visual_annex_zip_url)
WHERE id = $1
RETURNING *;
