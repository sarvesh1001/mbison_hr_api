-- ============================================================================
-- seed_fake_data.sql (mbison_hr_db)
-- 1. Enriches your active test company (company_id = 2) for browser UI testing
-- 2. Seeds 100 concurrent companies (1001..1100) + 1,500 workers + 14,000 punches
-- 3. Queues 100 ResolvePeriod jobs + 100 Payroll Runs to stress-test worker pools
-- ============================================================================

DO $$
DECLARE
    target_cid BIGINT;
    hq_loc_id  BIGINT;
    fac_loc_id BIGINT;
    dept_stch  UUID;
    dept_pack  UUID;
    dept_adm   UUID;
    desig_op   UUID;
    desig_sup  UUID;
    desig_dir  UUID;
    shift_gen  UUID;
    cl_id      UUID;
    ml_id      UUID;
    emp_id     UUID;
    i          INT;
    d          INT;
BEGIN
    -- ── Part A: Enrich existing company (e.g. company_id = 2) for UI testing ──
    SELECT company_id INTO target_cid FROM hr_companies ORDER BY company_id DESC LIMIT 1;
    IF target_cid IS NOT NULL AND target_cid < 1000 THEN
        INSERT INTO hr_locations (company_id, name, code, timezone, geofence_radius_m, is_default)
        VALUES (target_cid, 'Unit 2 Factory', 'FAC2', 'Asia/Kolkata', 200, false)
        ON CONFLICT (company_id, name) DO NOTHING;

        SELECT id INTO hq_loc_id FROM hr_locations WHERE company_id = target_cid ORDER BY is_default DESC, id ASC LIMIT 1;
        SELECT id INTO fac_loc_id FROM hr_locations WHERE company_id = target_cid AND code = 'FAC2' LIMIT 1;
        IF fac_loc_id IS NULL THEN fac_loc_id := hq_loc_id; END IF;

        INSERT INTO hr_org_units (company_id, unit_type, name, code) VALUES
            (target_cid, 'department',  'Stitching',  'STCH'),
            (target_cid, 'department',  'Packing',    'PACK'),
            (target_cid, 'department',  'Admin',      'ADM'),
            (target_cid, 'designation', 'Operator',   'OP'),
            (target_cid, 'designation', 'Supervisor', 'SUP'),
            (target_cid, 'designation', 'Director',   'DIR')
        ON CONFLICT (company_id, unit_type, name) DO NOTHING;

        SELECT org_unit_id INTO dept_stch FROM hr_org_units WHERE company_id = target_cid AND unit_type = 'department'  AND name = 'Stitching';
        SELECT org_unit_id INTO dept_pack FROM hr_org_units WHERE company_id = target_cid AND unit_type = 'department'  AND name = 'Packing';
        SELECT org_unit_id INTO dept_adm  FROM hr_org_units WHERE company_id = target_cid AND unit_type = 'department'  AND name = 'Admin';
        SELECT org_unit_id INTO desig_op  FROM hr_org_units WHERE company_id = target_cid AND unit_type = 'designation' AND name = 'Operator';
        SELECT org_unit_id INTO desig_sup FROM hr_org_units WHERE company_id = target_cid AND unit_type = 'designation' AND name = 'Supervisor';
        SELECT org_unit_id INTO desig_dir FROM hr_org_units WHERE company_id = target_cid AND unit_type = 'designation' AND name = 'Director';

        INSERT INTO hr_shifts (company_id, name, start_time, end_time, allow_overtime, is_default)
        VALUES (target_cid, 'General Shift', '09:30:00', '18:30:00', true, true)
        ON CONFLICT (company_id, name) DO NOTHING;
        SELECT shift_id INTO shift_gen FROM hr_shifts WHERE company_id = target_cid ORDER BY is_default DESC LIMIT 1;

        -- Director exempt from biometric punching
        INSERT INTO hr_attendance_policies (company_id, scope_type, designation_id, shift_id, attendance_required, notes)
        VALUES (target_cid, 'designation', desig_dir, shift_gen, false, 'Directors exempt from daily punch')
        ON CONFLICT DO NOTHING;

        -- 15 realistic employees
        FOR i IN 1..15 LOOP
            INSERT INTO hr_employees (
                company_id, employee_code, biometric_code, full_name,
                department_id, designation_id, work_location_id, hire_date
            ) VALUES (
                target_cid,
                'DEMO' || LPAD(i::text, 3, '0'),
                (200 + i)::text,
                CASE i
                    WHEN 1 THEN 'Asha Verma'
                    WHEN 2 THEN 'Vikram Singh'
                    WHEN 3 THEN 'Pooja Rani'
                    WHEN 4 THEN 'Suresh Yadav'
                    WHEN 5 THEN 'Meena Devi'
                    WHEN 6 THEN 'Rakesh Kumar'
                    WHEN 7 THEN 'Sunita Kumari'
                    WHEN 8 THEN 'Deepak Sharma'
                    WHEN 9 THEN 'Kavita Patel'
                    WHEN 10 THEN 'Arjun Chauhan'
                    WHEN 11 THEN 'Neha Gupta'
                    WHEN 12 THEN 'Manoj Tiwari'
                    WHEN 13 THEN 'Anil Mehta'
                    WHEN 14 THEN 'Priya Nair'
                    ELSE 'Rajesh Agarwal'
                END,
                CASE WHEN i <= 8 THEN dept_stch WHEN i <= 13 THEN dept_pack ELSE dept_adm END,
                CASE WHEN i = 15 THEN desig_dir WHEN i IN (4, 10) THEN desig_sup ELSE desig_op END,
                CASE WHEN i % 2 = 0 THEN fac_loc_id ELSE hq_loc_id END,
                CURRENT_DATE - 45
            )
            ON CONFLICT (company_id, employee_code) DO NOTHING;
        END LOOP;

        -- Seed 7 days of punches for DEMO001..DEMO012 (leaving DEMO013-014 absent & DEMO015 exempt!)
        FOR emp_id IN
            SELECT employee_id FROM hr_employees
            WHERE company_id = target_cid AND employee_code BETWEEN 'DEMO001' AND 'DEMO012'
        LOOP
            FOR d IN 0..6 LOOP
                IF EXTRACT(DOW FROM (CURRENT_DATE - d)) <> 0 THEN
                    INSERT INTO attendance_events (
                        company_id, employee_id, work_location_id, event_type,
                        event_time, event_tz, event_offset_minutes, event_date_local,
                        source_type, verification_mode, dedup_key
                    ) VALUES (
                        target_cid, emp_id, hq_loc_id, 'check_in',
                        ((CURRENT_DATE - d)::timestamp + TIME '09:35:00') AT TIME ZONE 'Asia/Kolkata',
                        'Asia/Kolkata', 330, CURRENT_DATE - d,
                        'android_kiosk', 'face', 'seed:' || target_cid || ':' || emp_id || ':' || d || ':in'
                    ) ON CONFLICT (company_id, dedup_key) DO NOTHING;

                    INSERT INTO attendance_events (
                        company_id, employee_id, work_location_id, event_type,
                        event_time, event_tz, event_offset_minutes, event_date_local,
                        source_type, verification_mode, dedup_key
                    ) VALUES (
                        target_cid, emp_id, hq_loc_id, 'check_out',
                        ((CURRENT_DATE - d)::timestamp + TIME '18:55:00') AT TIME ZONE 'Asia/Kolkata',
                        'Asia/Kolkata', 330, CURRENT_DATE - d,
                        'android_kiosk', 'face', 'seed:' || target_cid || ':' || emp_id || ':' || d || ':out'
                    ) ON CONFLICT (company_id, dedup_key) DO NOTHING;
                END IF;
            END LOOP;
        END LOOP;

        -- Leave Types (CL + Restricted Maternity Leave)
        INSERT INTO leave_types (company_id, code, name, is_paid, annual_quota, is_restricted, description)
        VALUES
            (target_cid, 'CL', 'Casual Leave', true, 12, false, 'Standard annual casual leave'),
            (target_cid, 'ML', 'Maternity Leave', true, 182, true, 'Requires medical certificate; HR grant only')
        ON CONFLICT (company_id, code) DO NOTHING;

        -- Salary Templates
        INSERT INTO hr_salary_templates (company_id, scope_type, name, monthly_gross, components, pf_enabled, esi_enabled, pt_enabled)
        VALUES (
            target_cid, 'company', 'Default Factory Package', 18000,
            '[{"code":"BASIC","amount":9000},{"code":"HRA","amount":5000},{"code":"CONV","amount":4000}]'::jsonb,
            true, true, true
        ) ON CONFLICT DO NOTHING;

        -- Queue ResolvePeriod for your test company
        INSERT INTO hr_attendance_jobs (company_id, requested_by, job_type, status, total_units, payload)
        VALUES (
            target_cid, gen_random_uuid(), 'resolve_period', 'queued', 105,
            jsonb_build_object('start_date', (CURRENT_DATE - 6)::text, 'end_date', CURRENT_DATE::text, 'finalize', true)
        );
    END IF;
END $$;

-- ── Part B: Seed 100 Concurrent Companies (1001..1100) + Queue Jobs ──────────
INSERT INTO hr_companies (
    company_id, company_uuid, name, slug, status, plan_code, subscription_status,
    timezone, trial_ends_at, current_period_start, current_period_end
)
SELECT
    1000 + g,
    gen_random_uuid(),
    'LoadTest Factory #' || g,
    'loadtest-factory-' || g,
    CASE WHEN g % 3 = 0 THEN 'active' ELSE 'trial' END,
    'hr_pro',
    CASE WHEN g % 3 = 0 THEN 'active' ELSE 'trialing' END,
    'Asia/Kolkata',
    now() + INTERVAL '14 days',
    now(),
    now() + INTERVAL '30 days'
FROM generate_series(1, 100) AS g
ON CONFLICT (company_id) DO NOTHING;

INSERT INTO hr_subscriptions (
    company_id, plan_code, status, billing_cycle, duration_days,
    period_start, period_end, amount_inr, price_locked_in
)
SELECT
    1000 + g, 'hr_pro',
    CASE WHEN g % 3 = 0 THEN 'active' ELSE 'trialing' END,
    'monthly', 30, now(), now() + INTERVAL '30 days', 600.00, 600.00
FROM generate_series(1, 100) AS g
ON CONFLICT DO NOTHING;

INSERT INTO hr_locations (company_id, name, code, timezone, is_default)
SELECT 1000 + g, 'Head Office', 'HQ', 'Asia/Kolkata', true
FROM generate_series(1, 100) AS g
ON CONFLICT (company_id, name) DO NOTHING;

INSERT INTO hr_shifts (company_id, name, start_time, end_time, allow_overtime, is_default)
SELECT 1000 + g, 'General Shift', '09:30:00', '18:30:00', true, true
FROM generate_series(1, 100) AS g
ON CONFLICT (company_id, name) DO NOTHING;

INSERT INTO hr_salary_templates (company_id, scope_type, name, monthly_gross, components, pf_enabled, esi_enabled, pt_enabled)
SELECT
    1000 + g, 'company', 'Standard Staff', 18000,
    '[{"code":"BASIC","amount":9000},{"code":"HRA","amount":9000}]'::jsonb,
    true, true, true
FROM generate_series(1, 100) AS g
ON CONFLICT DO NOTHING;

-- 15 employees per company = 1,500 workers across 100 companies
INSERT INTO hr_employees (company_id, employee_code, biometric_code, full_name, work_location_id, hire_date)
SELECT
    1000 + g,
    'EMP' || LPAD(e::text, 3, '0'),
    (100 + e)::text,
    'Worker ' || g || '-' || e,
    l.id,
    CURRENT_DATE - 30
FROM generate_series(1, 100) AS g
CROSS JOIN generate_series(1, 15) AS e
JOIN hr_locations l ON l.company_id = 1000 + g AND l.is_default = true
ON CONFLICT (company_id, employee_code) DO NOTHING;

-- 5 days of check-in & check-out punches across all 1,500 workers (15,000 events!)
INSERT INTO attendance_events (
    company_id, employee_id, work_location_id, event_type,
    event_time, event_tz, event_offset_minutes, event_date_local,
    source_type, verification_mode, dedup_key
)
SELECT
    emp.company_id, emp.employee_id, emp.work_location_id, ev.ev_type,
    ((CURRENT_DATE - d)::timestamp + ev.tm) AT TIME ZONE 'Asia/Kolkata',
    'Asia/Kolkata', 330, CURRENT_DATE - d,
    'adms_push', 'fingerprint',
    'load:' || emp.company_id || ':' || emp.employee_id || ':' || d || ':' || ev.ev_type
FROM hr_employees emp
CROSS JOIN generate_series(0, 4) AS d
CROSS JOIN (VALUES ('check_in', TIME '09:32:00'), ('check_out', TIME '19:05:00')) AS ev(ev_type, tm)
WHERE emp.company_id BETWEEN 1001 AND 1100
ON CONFLICT (company_id, dedup_key) DO NOTHING;

-- Queue 100 concurrent ResolvePeriod jobs (1 per company)
INSERT INTO hr_attendance_jobs (company_id, requested_by, job_type, status, total_units, payload)
SELECT
    1000 + g,
    gen_random_uuid(),
    'resolve_period',
    'queued',
    75,
    jsonb_build_object('start_date', (CURRENT_DATE - 4)::text, 'end_date', CURRENT_DATE::text, 'finalize', true)
FROM generate_series(1, 100) AS g;

-- Queue 100 concurrent Payroll Runs (1,500 payroll_employee_jobs)
WITH new_runs AS (
    INSERT INTO payroll_runs (company_id, period_start, period_end, status, total_employees, created_by)
    SELECT 1000 + g, CURRENT_DATE - 4, CURRENT_DATE, 'executing', 15, gen_random_uuid()
    FROM generate_series(1, 100) AS g
    RETURNING run_id, company_id
)
INSERT INTO payroll_employee_jobs (run_id, company_id, employee_id, status)
SELECT nr.run_id, nr.company_id, e.employee_id, 'pending'
FROM new_runs nr
JOIN hr_employees e ON e.company_id = nr.company_id;