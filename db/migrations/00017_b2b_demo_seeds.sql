-- +goose NO TRANSACTION
-- +goose Up

-- 1. Seed corporate demo partner matching Figma B2B ESG Dashboard
INSERT INTO companies (
    id, legal_name, idx_ojk_ticker, vector_logo_url, pic_name, work_email, contact_phone,
    mandatory_framework, biodiversity_standard, reporting_frequency, export_format,
    external_auditor_direct_access, annual_fragment_target, baseline_survival_benchmark,
    target_sroi_ratio, default_plaque_inscription_text, public_transparency_feed_enabled,
    send_monthly_cleaning_cert
) VALUES (
    '0193297a-96e0-7988-9271-e0e649ce4901',
    'PT Samudera Nusantara Tbk',
    'SMDR',
    'https://api.ourprojects.my.id/assets/bioverse-logo.svg',
    'Budi Santoso',
    'esg@samudera.id',
    '+62215550199',
    'POJK_51_2017',
    'GRI_101',
    'quarterly',
    'pdf_csv',
    true,
    10000,
    66.67,
    4.12,
    'PT SAMUDERA NUSANTARA TBK — BANGSRING REEF GUARDIAN',
    true,
    true
) ON CONFLICT (id) DO NOTHING;

-- 2. Seed B2B package, contract, and sponsored quota
INSERT INTO b2b_packages (
    id, sku_code, name, package_type, currency_code, price_amount,
    spider_frames_count, coral_fragments_count, tree_seedlings_count,
    includes_plaque, includes_dashboard, is_active
) VALUES (
    '0193297a-96e0-7988-9271-e0e649ce4911',
    'RIDGE_TO_REEF_ENTERPRISE',
    'Ridge-to-Reef Enterprise',
    'enterprise_suite',
    'USD',
    8500.00,
    14,
    210,
    100,
    true,
    true,
    true
) ON CONFLICT (sku_code) DO NOTHING;

INSERT INTO company_members (
    id, company_id, invited_email, full_name, role, permission, is_accepted
) VALUES (
    '0193297a-96e0-7988-9271-e0e649ce4921',
    '0193297a-96e0-7988-9271-e0e649ce4901',
    'esg@samudera.id',
    'Budi Santoso',
    'corporate_admin',
    'admin',
    true
) ON CONFLICT (id) DO NOTHING;

INSERT INTO company_members (
    id, company_id, invited_email, full_name, role, permission, is_accepted
) VALUES (
    '0193297a-96e0-7988-9271-e0e649ce4922',
    '0193297a-96e0-7988-9271-e0e649ce4901',
    'auditor@pwc-verify.example.com',
    'PwC External Auditor',
    'external_auditor',
    'view_only',
    true
) ON CONFLICT (id) DO NOTHING;

INSERT INTO b2b_contracts (
    id, company_id, package_id, created_by_member_id, status,
    currency_code, contract_value, start_date, end_date, auto_renew
) VALUES (
    '0193297a-96e0-7988-9271-e0e649ce4931',
    '0193297a-96e0-7988-9271-e0e649ce4901',
    '0193297a-96e0-7988-9271-e0e649ce4911',
    '0193297a-96e0-7988-9271-e0e649ce4921',
    'active',
    'USD',
    8500.00,
    '2026-01-01',
    '2026-12-31',
    true
) ON CONFLICT (id) DO NOTHING;

INSERT INTO sponsored_adoption_quotas (
    id, company_id, contract_id, project_id, total_quota, used_quota, is_active
) VALUES (
    '0193297a-96e0-7988-9271-e0e649ce4941',
    '0193297a-96e0-7988-9271-e0e649ce4901',
    '0193297a-96e0-7988-9271-e0e649ce4931',
    '0193297a-96e0-7988-9271-e0e649ce4201',
    12500,
    12450,
    true
) ON CONFLICT (id) DO NOTHING;

-- 3. Seed corporate spider frames in Nusa Penida / Bangsring zone
INSERT INTO spider_frames (
    id, frame_code, company_id, zone_id, depth_meters, latitude, longitude,
    max_capacity_fragments, fragments_planted, physical_health_status,
    plaque_inscription_text, plaque_material, biofouling_status, is_active
) VALUES (
    '0193297a-96e0-7988-9271-e0e649ce4951',
    'SLM-04A',
    '0193297a-96e0-7988-9271-e0e649ce4901',
    '0193297a-96e0-7988-9271-e0e649ce4102',
    6.20,
    -8.1234000,
    114.4321000,
    15,
    15,
    'healthy',
    'PT SAMUDERA NUSANTARA TBK — BANGSRING REEF GUARDIAN',
    'Laser-engraved marine grade stainless steel',
    'Clean',
    true
) ON CONFLICT (id) DO NOTHING;

-- 4. Seed POJK 51 / GRI 304 biodiversity metrics
INSERT INTO esg_biodiversity_metrics (
    id, company_id, fiscal_year, fiscal_quarter, indicator_name, unit,
    baseline_value, current_value, target_value, variance_percentage, status
) VALUES
    ('0193297a-96e0-7988-9271-e0e649ce4961', '0193297a-96e0-7988-9271-e0e649ce4901', 2026, 3, 'Hard Coral Cover Percentage', '%', 14.20, 38.60, 30.00, 24.40, 'compliant'),
    ('0193297a-96e0-7988-9271-e0e649ce4962', '0193297a-96e0-7988-9271-e0e649ce4901', 2026, 3, 'Reef Fish Biomass Density', 'g/100m2', 420.00, 1180.00, 800.00, 181.00, 'compliant'),
    ('0193297a-96e0-7988-9271-e0e649ce4963', '0193297a-96e0-7988-9271-e0e649ce4901', 2026, 3, 'Coral Acclimatization Rate', '%', 66.67, 84.20, 66.67, 17.50, 'compliant'),
    ('0193297a-96e0-7988-9271-e0e649ce4964', '0193297a-96e0-7988-9271-e0e649ce4901', 2026, 3, 'Shannon-Wiener Index (H'')', 'index', 1.12, 2.64, 2.20, 1.52, 'compliant')
ON CONFLICT (id) DO NOTHING;

-- 5. Seed subsea telemetry log
INSERT INTO subsea_telemetry_logs (
    id, zone_id, spider_frame_id, water_temperature_celsius, temperature_status,
    salinity_psu, visibility_meters, camera_station_code, recorded_at
) VALUES (
    '0193297a-96e0-7988-9271-e0e649ce4971',
    '0193297a-96e0-7988-9271-e0e649ce4102',
    '0193297a-96e0-7988-9271-e0e649ce4951',
    27.40,
    'Normal',
    34.20,
    12.50,
    'Akaso Brave 4K #02',
    NOW() - INTERVAL '2 hours'
) ON CONFLICT (id) DO NOTHING;

-- 6. Seed verified photographic evidence (Months 1, 3, 6)
INSERT INTO media_evidences (
    id, project_id, spider_frame_id, company_id, media_type,
    milestone_month, milestone_title, subtitle_metrics, media_url,
    gps_latitude, gps_longitude, depth_meters, is_verified_healthy,
    exif_metadata, captured_at
) VALUES
    ('0193297a-96e0-7988-9271-e0e649ce4981', '0193297a-96e0-7988-9271-e0e649ce4201', '0193297a-96e0-7988-9271-e0e649ce4951', '0193297a-96e0-7988-9271-e0e649ce4901', 'photo', 1, 'Initial Growth', 'Akaso 4K • 5.8m Depth', 'https://images.unsplash.com/photo-1546026423-cc4642628d2b?w=800', -8.1234000, 114.4321000, 5.80, true, '{"camera_make":"Akaso","camera_model":"Brave 4K","has_gps":true}'::jsonb, NOW() - INTERVAL '90 days'),
    ('0193297a-96e0-7988-9271-e0e649ce4982', '0193297a-96e0-7988-9271-e0e649ce4201', '0193297a-96e0-7988-9271-e0e649ce4951', '0193297a-96e0-7988-9271-e0e649ce4901', 'photo', 3, 'Branching Growth', 'Akaso 4K • 6.2m Depth', 'https://images.unsplash.com/photo-1583212292454-1fe6229603b7?w=800', -8.1234000, 114.4321000, 6.20, true, '{"camera_make":"Akaso","camera_model":"Brave 4K","has_gps":true}'::jsonb, NOW() - INTERVAL '30 days'),
    ('0193297a-96e0-7988-9271-e0e649ce4983', '0193297a-96e0-7988-9271-e0e649ce4201', '0193297a-96e0-7988-9271-e0e649ce4951', '0193297a-96e0-7988-9271-e0e649ce4901', 'photo', 6, 'Colony Formation', 'Akaso 4K • 6.4m Depth', 'https://images.unsplash.com/photo-1544551763-46a013bb70d5?w=800', -8.1234000, 114.4321000, 6.40, true, '{"camera_make":"Akaso","camera_model":"Brave 4K","has_gps":true}'::jsonb, NOW() - INTERVAL '3 days')
ON CONFLICT (id) DO NOTHING;

-- 7. Seed ESG audit report & PR asset
INSERT INTO esg_audit_reports (
    id, company_id, generated_by_member_id, title, fiscal_year, fiscal_quarter,
    reporting_period_label, pojk51_readiness_pct, gri_criteria_met, assurance_grade, auditor_status
) VALUES (
    '0193297a-96e0-7988-9271-e0e649ce4991',
    '0193297a-96e0-7988-9271-e0e649ce4901',
    '0193297a-96e0-7988-9271-e0e649ce4921',
    'FY 2026 Q3 POJK 51 & GRI 304 Marine Biodiversity Audit',
    2026,
    3,
    'Q3 2026',
    100.00,
    12,
    'Grade_A',
    'certified'
) ON CONFLICT (id) DO NOTHING;

INSERT INTO corporate_pr_assets (
    id, company_id, spider_frame_id, asset_category, title, file_format, file_url
) VALUES (
    '0193297a-96e0-7988-9271-e0e649ce4995',
    '0193297a-96e0-7988-9271-e0e649ce4901',
    '0193297a-96e0-7988-9271-e0e649ce4951',
    'plaque_3d',
    'Company Logo Plaque (Seabed) — Frame SLM-04A',
    'SVG/ZIP',
    '/v1/b2b/pr-kit'
) ON CONFLICT (id) DO NOTHING;

-- +goose Down
-- Non-destructive seed down
