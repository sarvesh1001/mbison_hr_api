// mbison-hr-api/scripts/seed_and_stress_100.go
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	authBase = "http://localhost:8081"
	hrBase   = "http://localhost:8082"
)

var client = &http.Client{Timeout: 30 * time.Second}

type tenantCtx struct {
	Index      int
	CompanyID  int64
	Slug       string
	Token      string
	Loc1ID     int64
	DeptID     string
	DesigOpID  string
	DesigDirID string
	DevToken   string
}

func doJSON(method, url, token string, extraHeaders map[string]string, body any, out any) (int, []byte, error) {
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	for attempt := 0; attempt < 5; attempt++ {
		req, err := http.NewRequest(method, url, rdr)
		if err != nil {
			return 0, nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		for k, v := range extraHeaders {
			req.Header.Set(k, v)
		}
		resp, err := client.Do(req)
		if err != nil {
			return 0, nil, err
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		if resp.StatusCode == http.StatusTooManyRequests {
			time.Sleep(1500 * time.Millisecond)
			if body != nil {
				b, _ := json.Marshal(body)
				rdr = bytes.NewReader(b)
			}
			continue
		}
		if out != nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
			_ = json.Unmarshal(raw, out)
		}
		return resp.StatusCode, raw, nil
	}
	return 429, nil, fmt.Errorf("rate limited after retries")
}

func main() {
	numCompanies := 100
	if v := os.Getenv("STRESS_COMPANIES"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			numCompanies = n
		}
	}

	runTag := time.Now().Unix()
	fmt.Printf("==> Seeding & Stress Testing %d companies (tag=%d)...\n", numCompanies, runTag)

	tenants := make([]*tenantCtx, numCompanies)
	var setupErrs atomic.Int64

	// Phase 1: Create companies in mbison-auth + activate HR (hr_pro ₹600/mo)
	// Paced modestly to stay friendly with auth login rate limits.
	sem := make(chan struct{}, 5)
	var wg sync.WaitGroup
	for i := range numCompanies {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			slug := fmt.Sprintf("stress-co-%d-%d", runTag, idx+1)
			phone := fmt.Sprintf("+919%09d", (runTag%100000)*1000+int64(idx+1))
			username := fmt.Sprintf("owner_%d_%d", runTag, idx+1)

			var compResp struct {
				Success bool `json:"success"`
				Data    struct {
					CompanyID int64 `json:"company_id"`
				} `json:"data"`
			}
			code, raw, err := doJSON("POST", authBase+"/api/v1/platform/identity/companies", "dev-super-admin", nil, map[string]any{
				"name": fmt.Sprintf("Factory %d (%d)", idx+1, runTag),
				"slug": slug,
				"owner": map[string]any{
					"username":  username,
					"full_name": fmt.Sprintf("Owner %d", idx+1),
					"phone":     phone,
					"password":  "TestPassword@123",
				},
			}, &compResp)
			if err != nil || code >= 300 || !compResp.Success {
				setupErrs.Add(1)
				fmt.Printf("[setup %d] company create failed (%d): %s %v\n", idx+1, code, string(raw), err)
				return
			}

			devID := fmt.Sprintf("stress-dev-%d", idx+1)
			var loginResp struct {
				Data struct {
					Tokens struct {
						AccessToken  string `json:"access_token"`
						RefreshToken string `json:"refresh_token"`
					} `json:"tokens"`
				} `json:"data"`
			}
			code, raw, err = doJSON("POST", authBase+"/api/v1/auth/login", "", nil, map[string]any{
				"identifier": phone,
				"password":   "TestPassword@123",
				"app":        "hr",
				"device_id":  devID,
			}, &loginResp)
			if err != nil || code >= 300 {
				setupErrs.Add(1)
				fmt.Printf("[setup %d] login failed (%d): %s\n", idx+1, code, string(raw))
				return
			}

			tok := loginResp.Data.Tokens.AccessToken
			hdr := map[string]string{"X-Device-ID": devID}

			// Activate HR (hr_pro ₹600/mo trial)
			code, raw, _ = doJSON("POST", hrBase+"/api/v1/hr/onboarding", tok, hdr, map[string]any{
				"company_name":      fmt.Sprintf("Factory %d", idx+1),
				"default_site_name": "Head Office",
				"plan_code":         "hr_pro",
				"timezone":          "Asia/Kolkata",
			}, nil)
			if code >= 300 {
				setupErrs.Add(1)
				fmt.Printf("[setup %d] onboarding failed (%d): %s\n", idx+1, code, string(raw))
				return
			}

			// Refresh token to upgrade hr_onboarding -> hr_owner
			var refResp struct {
				Data struct {
					Tokens struct {
						AccessToken string `json:"access_token"`
					} `json:"tokens"`
				} `json:"data"`
			}
			code, _, _ = doJSON("POST", authBase+"/api/v1/auth/refresh", "", nil, map[string]any{
				"refresh_token": loginResp.Data.Tokens.RefreshToken,
				"device_id":     devID,
			}, &refResp)
			if code < 300 && refResp.Data.Tokens.AccessToken != "" {
				tok = refResp.Data.Tokens.AccessToken
			}

			// Fetch default location, create org units, shift, exempt policy, device & salary template
			var locs struct {
				Data []struct {
					ID int64 `json:"id"`
				} `json:"data"`
			}
			_, _, _ = doJSON("GET", hrBase+"/api/v1/hr/locations", tok, hdr, nil, &locs)
			var locID int64 = 1
			if len(locs.Data) > 0 {
				locID = locs.Data[0].ID
			}

			var deptResp, opResp, dirResp struct {
				Data struct {
					OrgUnitID string `json:"org_unit_id"`
				} `json:"data"`
			}
			_, _, _ = doJSON("POST", hrBase+"/api/v1/hr/org-units", tok, hdr, map[string]any{"unit_type": "department", "name": "Stitching", "code": "STCH"}, &deptResp)
			_, _, _ = doJSON("POST", hrBase+"/api/v1/hr/org-units", tok, hdr, map[string]any{"unit_type": "designation", "name": "Operator", "code": "OP"}, &opResp)
			_, _, _ = doJSON("POST", hrBase+"/api/v1/hr/org-units", tok, hdr, map[string]any{"unit_type": "designation", "name": "Director", "code": "DIR"}, &dirResp)

			_, _, _ = doJSON("POST", hrBase+"/api/v1/attendance/shifts", tok, hdr, map[string]any{
				"name": "General Shift", "start_time": "09:30:00", "end_time": "18:30:00",
				"allow_overtime": true, "is_default": true,
			}, nil)
			if dirResp.Data.OrgUnitID != "" {
				_, _, _ = doJSON("POST", hrBase+"/api/v1/attendance/policies", tok, hdr, map[string]any{
					"scope_type": "designation", "designation_id": dirResp.Data.OrgUnitID, "attendance_required": false,
				}, nil)
			}
			_, _, _ = doJSON("POST", hrBase+"/api/v1/hr/payroll/salary-templates", tok, hdr, map[string]any{
				"scope_type": "company", "name": "Standard Staff", "monthly_gross": 18000,
				"pf_enabled": true, "esi_enabled": true, "pt_enabled": true,
			}, nil)

			var devResp struct {
				Data struct {
					DeviceID string `json:"device_id"`
				} `json:"data"`
			}
			_, _, _ = doJSON("POST", hrBase+"/api/v1/attendance/devices", tok, hdr, map[string]any{
				"device_name": "Main Gate Kiosk", "source_type": "android_kiosk", "work_location_id": locID,
			}, &devResp)
			var tokResp struct {
				Data struct {
					DeviceToken string `json:"device_token"`
				} `json:"data"`
			}
			_, _, _ = doJSON("POST", hrBase+"/api/v1/attendance/devices/"+devResp.Data.DeviceID+"/tokens", tok, hdr, nil, &tokResp)

			tenants[idx] = &tenantCtx{
				Index: idx + 1, CompanyID: compResp.Data.CompanyID, Slug: slug,
				Token: tok, Loc1ID: locID, DeptID: deptResp.Data.OrgUnitID,
				DesigOpID: opResp.Data.OrgUnitID, DesigDirID: dirResp.Data.OrgUnitID,
				DevToken: tokResp.Data.DeviceToken,
			}
		}(i)
	}
	wg.Wait()
	fmt.Printf("Phase 1 done: %d companies ready (setup errors=%d)\n", numCompanies, setupErrs.Load())

	// Phase 2: CONCURRENT STORM across all 100 companies simultaneously!
	startGate := make(chan struct{})
	var http5xx atomic.Int64
	var bulkDone, resolveDone, payrollDone atomic.Int64
	t0 := time.Now()

	for _, t := range tenants {
		if t == nil {
			continue
		}
		wg.Add(1)
		go func(tc *tenantCtx) {
			defer wg.Done()
			<-startGate
			hdr := map[string]string{"X-Device-ID": fmt.Sprintf("stress-dev-%d", tc.Index)}

			// 1. Enqueue 10 employees via Bulk CSV (9 Operators + 1 Exempt Director)
			var csvLines []string
			csvLines = append(csvLines, "employee_code,biometric_code,full_name,work_location,department,designation,hire_date")
			for e := 1; e <= 9; e++ {
				csvLines = append(csvLines, fmt.Sprintf("EMP%03d,%d,Worker %d-%d,Head Office,Stitching,Operator,2026-01-01", e, 100+e, tc.Index, e))
			}
			csvLines = append(csvLines, fmt.Sprintf("EMP010,110,Director %d,Head Office,,Director,2026-01-01", tc.Index))

			var bulkEnq struct {
				Data struct {
					Job struct {
						JobID string `json:"job_id"`
					} `json:"job"`
				} `json:"data"`
			}
			code, _, _ := doJSON("POST", hrBase+"/api/v1/hr/employees/bulk", tc.Token, hdr, map[string]string{
				"csv": strings.Join(csvLines, "\n"),
			}, &bulkEnq)
			if code >= 500 {
				http5xx.Add(1)
				return
			}
			// Poll bulk import job
			for range 60 {
				var jobResp struct {
					Data struct {
						Status string `json:"status"`
					} `json:"data"`
				}
				_, _, _ = doJSON("GET", hrBase+"/api/v1/hr/employees/bulk/"+bulkEnq.Data.Job.JobID, tc.Token, hdr, nil, &jobResp)
				if jobResp.Data.Status == "completed" || jobResp.Data.Status == "partial" || jobResp.Data.Status == "failed" {
					break
				}
				time.Sleep(300 * time.Millisecond)
			}
			bulkDone.Add(1)

			// 2. Test Encrypted Bank/KYC on EMP001
			var empList struct {
				Data []struct {
					EmployeeID   string `json:"employee_id"`
					EmployeeCode string `json:"employee_code"`
				} `json:"data"`
			}
			_, _, _ = doJSON("GET", hrBase+"/api/v1/hr/employees", tc.Token, hdr, nil, &empList)
			if len(empList.Data) > 0 {
				c, _, _ := doJSON("PUT", hrBase+"/api/v1/hr/employees/"+empList.Data[0].EmployeeID+"/bank-kyc", tc.Token, hdr, map[string]any{
					"pan": "ABCDE1234F", "uan": "100123456789", "esic_no": "3112345678",
					"bank_account_no": "123456789012", "ifsc_code": "HDFC0001234", "bank_name": "HDFC Bank",
				}, nil)
				if c >= 500 {
					http5xx.Add(1)
				}
			}

			// 3. Ingest 5 days of biometric punches via Kiosk batch endpoint
			today := time.Now().UTC()
			var events []map[string]any
			for dayOffset := 0; dayOffset < 5; dayOffset++ {
				d := today.AddDate(0, 0, -dayOffset)
				inT := time.Date(d.Year(), d.Month(), d.Day(), 4, 0, 0, 0, time.UTC)  // 09:30 IST
				outT := time.Date(d.Year(), d.Month(), d.Day(), 13, 30, 0, 0, time.UTC) // 19:00 IST
				for e := 1; e <= 9; e++ {
					bio := fmt.Sprintf("%d", 100+e)
					events = append(events,
						map[string]any{"device_user_code": bio, "event_type": "check_in", "verification_mode": "pin", "event_time": inT},
						map[string]any{"device_user_code": bio, "event_type": "check_out", "verification_mode": "pin", "event_time": outT},
					)
				}
			}
			if tc.DevToken != "" {
				c, _, _ := doJSON("POST", hrBase+"/api/v1/attendance-device/batch/ingest", "", map[string]string{
					"X-Device-Token": tc.DevToken,
				}, map[string]any{"events": events}, nil)
				if c >= 500 {
					http5xx.Add(1)
				}
			}

			// 4. Enqueue ResolvePeriod (5 days) concurrently across 100 companies
			fromStr := today.AddDate(0, 0, -4).Format("2006-01-02")
			toStr := today.Format("2006-01-02")
			var resEnq struct {
				Data struct {
					Job struct {
						JobID string `json:"job_id"`
					} `json:"job"`
				} `json:"data"`
			}
			c, _, _ := doJSON("POST", hrBase+"/api/v1/attendance/resolve/period", tc.Token, hdr, map[string]any{
				"start_date": fromStr, "end_date": toStr, "finalize": true,
			}, &resEnq)
			if c >= 500 {
				http5xx.Add(1)
			} else if resEnq.Data.Job.JobID != "" {
				for range 60 {
					var jr struct {
						Data struct {
							Status string `json:"status"`
						} `json:"data"`
					}
					_, _, _ = doJSON("GET", hrBase+"/api/v1/attendance/jobs/"+resEnq.Data.Job.JobID, tc.Token, hdr, nil, &jr)
					if jr.Data.Status == "completed" || jr.Data.Status == "failed" {
						break
					}
					time.Sleep(300 * time.Millisecond)
				}
			}
			resolveDone.Add(1)

			// 5. Create & Execute Payroll Run concurrently
			var runResp struct {
				Data struct {
					RunID string `json:"run_id"`
				} `json:"data"`
			}
			c, _, _ = doJSON("POST", hrBase+"/api/v1/hr/payroll/runs", tc.Token, hdr, map[string]any{
				"period_start": fromStr, "period_end": toStr,
			}, &runResp)
			if c >= 500 {
				http5xx.Add(1)
				return
			}
			if runResp.Data.RunID != "" {
				c, _, _ = doJSON("POST", hrBase+"/api/v1/hr/payroll/runs/"+runResp.Data.RunID+"/execute", tc.Token, hdr, nil, nil)
				if c >= 500 {
					http5xx.Add(1)
				}
				for range 80 {
					var rr struct {
						Data struct {
							Status string `json:"status"`
						} `json:"data"`
					}
					_, _, _ = doJSON("GET", hrBase+"/api/v1/hr/payroll/runs/"+runResp.Data.RunID, tc.Token, hdr, nil, &rr)
					if rr.Data.Status == "calculated" || rr.Data.Status == "failed" {
						break
					}
					time.Sleep(400 * time.Millisecond)
				}
			}
			payrollDone.Add(1)

			// 6. Verify Dashboard & Monthly Muster MIS
			c1, _, _ := doJSON("GET", hrBase+"/api/v1/hr/dashboard/today", tc.Token, hdr, nil, nil)
			c2, _, _ := doJSON("GET", hrBase+"/api/v1/hr/reports/monthly-muster", tc.Token, hdr, nil, nil)
			if c1 >= 500 || c2 >= 500 {
				http5xx.Add(1)
			}
		}(t)
	}

	close(startGate) // Fire all 100 companies at once!
	wg.Wait()

	fmt.Printf("\n=== 100-COMPANY STRESS TEST COMPLETE in %s ===\n", time.Since(t0).Round(time.Millisecond))
	fmt.Printf("Bulk Imports Done: %d | Resolve Jobs Done: %d | Payroll Runs Done: %d | HTTP 5xx Errors: %d\n",
		bulkDone.Load(), resolveDone.Load(), payrollDone.Load(), http5xx.Load())
}