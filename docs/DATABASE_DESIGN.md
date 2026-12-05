# DATABASE_DESIGN — HRMS (PostgreSQL 17)

## 0. Conventions
- PK: `id UUID DEFAULT uuidv7()` (fallback `gen_random_uuid()`). Child-of-master lookups may use `SMALLINT`/`INT` codes where noted.
- Every tenant table: `company_id UUID NOT NULL REFERENCES companies(id)`; composite FKs `(company_id, x_id)` for same-tenant integrity where cheap.
- Std cols (S): `created_at timestamptz NOT NULL DEFAULT now()`, `updated_at timestamptz NOT NULL DEFAULT now()`, `created_by uuid`, `updated_by uuid`, `deleted_at timestamptz NULL` (soft delete), `version int NOT NULL DEFAULT 1` (optimistic lock).
- Money `NUMERIC(14,2)`; rates/percent `NUMERIC(7,4)`; qty `NUMERIC(14,3)`. No float.
- Dates: business dates `DATE` (company TZ, default `Asia/Kolkata`); instants `timestamptz` UTC.
- Status = `TEXT` + CHECK (small stable sets) or lookup table `m_*`; codes below as `enum(...)`.
- Unique w/ soft-delete: partial `UNIQUE (...) WHERE deleted_at IS NULL`.
- Effective-dated rules: `effective_from DATE NOT NULL, effective_to DATE NULL`; EXCLUDE constraint `USING gist (company_id WITH =, scope WITH =, daterange(effective_from, coalesce(effective_to,'infinity'),'[)') WITH &&)` (btree_gist).
- Migrations: ordered `YYYYMMDDHHMM_name.up.sql/.down.sql` (golang-migrate). No `schema.sql` accretion (P1). sqlc reads migrations. CI: migrate fresh -> `pg_dump -s` snapshot diff.
- JSON only for: audit old/new values, payload, flexible formula AST, config blobs.
- Naming: snake_case, plural tables; prefix by module (below). FK index always created.

## 1. Multi-tenant isolation
- Model: **shared schema, `company_id` on every tenant row**. Master = `companies`.
- Defence in depth (P5):
  1. sqlc queries always `WHERE company_id = $1`.
  2. **RLS** on all tenant tables:
     ```sql
     ALTER TABLE t ENABLE ROW LEVEL SECURITY; ALTER TABLE t FORCE ROW LEVEL SECURITY;
     CREATE POLICY tenant_iso ON t USING (company_id = current_setting('app.company_id')::uuid)
       WITH CHECK (company_id = current_setting('app.company_id')::uuid);
     ```
  3. App role `hrms_app` (no BYPASSRLS, not owner); `hrms_migrator` owner; `hrms_worker` (BYPASSRLS only for cross-tenant schedulers, sets tenant per job).
  4. Middleware: `BEGIN; SELECT set_config('app.company_id',$1,true)` per request tx.
  5. Test: per-table cross-tenant read/write must return 0/err.
- Global (non-tenant) reference tables: `ref_states`, `ref_statutory_*` templates (govt defaults), `ref_hsn_sac`, `ref_countries`, `permissions`.

## 2. Table catalogue
Legend: PK `id` implied; S = std cols; FK listed; IX = non-FK indexes; UQ = uniques.

### 2.1 Identity, RBAC, tenancy (`iam_`, `org_`)
| Table | Columns | Notes |
|---|---|---|
| `companies` | name, legal_name, code UQ, **gstin**, pan, cin, tan, gst_reg_type enum(regular,composition,unregistered), gst_state_code(2), address_line1/2, city, state_id FK ref_states, pincode, country, phone, email, website, logo_file_id, fy_start_month smallint default 4, timezone default 'Asia/Kolkata', currency default 'INR', employee_id_seed, status enum(pending,active,suspended,closed), signup_at, approved_by, S(no company_id) | GSTIN CHECK regex `^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$`; UQ(gstin) partial; state code == first 2 of GSTIN (CHECK) |
| `company_gst_registrations` | company_id, gstin UQ, state_id, trade_name, registration_date, is_primary, address, status | multi-GSTIN per company (branch states) |
| `company_signups` | email, company_name, gstin, contact_name, phone, otp_hash, otp_expires_at, verified_at, status enum(new,verified,approved,rejected), approved_company_id FK | public sign-up funnel; rate-limited |
| `iam_users` | company_id, email CITEXT, phone, password_hash(argon2id), full_name, user_type enum(admin,supervisor,employee), employee_id FK NULL, status enum(active,locked,disabled,invited), must_change_pw, last_login_at, failed_attempts, locked_until, mfa_secret_enc NULL, S | UQ(company_id,email) partial; IX(employee_id) |
| `iam_roles` | company_id NULL(system), code, name, dashboard enum(admin,supervisor,employee), is_system | |
| `permissions` (global) | code PK `module.resource.action` (e.g. `payroll.run.approve`), module, description | seeded |
| `iam_role_permissions` | role_id, permission_code | PK both |
| `iam_user_roles` | user_id, role_id | PK both |
| `iam_user_scopes` | user_id, scope_type enum(all,department,project,location,branch,employee), scope_ref_id uuid | supervisor data scope; consumed by every list query |
| `iam_sessions` | user_id, refresh_hash UQ, ua, ip, expires_at, revoked_at | + Redis denylist |
| `iam_password_resets` | user_id, token_hash, expires_at, used_at | |
| `iam_login_events` | company_id, user_id NULL, email, ip, ua, result enum(ok,bad_pw,locked,mfa_fail), at | "login transactions" report; partition monthly |

### 2.2 Company masters (`m_`)
| Table | Key columns | UQ |
|---|---|---|
| `m_branches` | code,name,address,state_id,gst_registration_id | (company,code) |
| `m_departments` | code,name,parent_id,head_employee_id | (company,code) |
| `m_designations` | code,name,level,grade,**emp_id_prefix**,emp_id_pad smallint,emp_id_seq bigint | (company,code) |
| `m_projects` | code,name,client_name,start/end,branch_id,status | (company,code) |
| `m_locations` | code,name,address,state_id,area_id,lat,lng,geofence_m | (company,code) |
| `m_areas` | code,name,state_id,zone (rate area: metro/non-metro) | (company,code) |
| `m_employee_types` | code,name(permanent,contract,trainee,consultant…),probation_days,pf_applicable,esi_applicable… | (company,code) |
| `m_holiday_lists` / `m_holidays` | list(name,year,location_id/state_id) → holiday(date,name,type enum(national,festival,optional),is_optional) | UQ(list,date) |
| `m_salary_heads` | code,name,type enum(earning,deduction,employer_contrib,reimbursement),calc_type enum(fixed,pct_of_head,formula,attendance_prorata),taxable bool,pf_wage bool,esi_wage bool,pt_wage bool,bonus_wage bool,lwf_wage bool,show_in_payslip,display_order,formula_id | (company,code) |
| `m_payroll_formulas` | code,name,expr_text,expr_ast JSONB,effective_from/to,version | safe-DSL (no eval); validated + dry-run |
| `m_advance_heads` | code,name,max_amount,max_installments,interest_pct,recovery_head_id,needs_approval | |
| `m_expense_categories` | code,name,type enum(travel,food,material,program,other),calc_mode enum(actual,per_km,fixed),rate_per_km,max_per_claim,needs_receipt,grade_limits JSONB,gl_head | travel master |
| `m_insurance_plans` | name,type enum(individual,group),insurer,policy_no,sum_insured,premium,employer_share_pct,start/end,renewal_alert_days | |
| `m_shifts` | code,name,start_time,end_time,is_overnight,grace_in_min,grace_out_min,half_day_min,full_day_min,break_min,weekly_off JSONB,ot_after_min | |
| `m_attendance_policies` | name,late_mark_after_min,lates_per_half_day,early_leave_min,ot_enabled,ot_rate_mult,regularization_window_days,max_regularizations_month,auto_absent_hours default 24,checkout_reminder_before_min,geo_required | |
| `m_leave_types` | code,name,paid,accrual enum(monthly,yearly,none,per_days_worked),accrual_qty,max_balance,carry_forward,max_carry,encashable,encash_max,min_service_days,gender_restr,sandwich_rule,half_day_allowed,doc_required_after_days,applicable_emp_types | |
| `m_notification_settings` | event_type,enabled,channel enum(email,in_app),send_time,frequency enum(daily,weekly),to_employee,to_supervisor,to_admin,params JSONB | per company; drives §2.6 |
| `m_id_formats` | entity('employee'),pattern e.g. `{DESG}{YY}{SEQ:5}`,reset enum(never,yearly) | designation-based ID gen; seq in `m_designations.emp_id_seq` w/ `FOR UPDATE` |
| `m_document_types` | code,name,mandatory,expiry_tracked | |
| `m_sequences` | name,prefix,next_val,pad | invoice/voucher/payslip nos. |

### 2.3 Statutory & tax masters (effective-dated, state/area-wise)
Global defaults `ref_*` seeded by us; company copies/overrides in `st_*` (so Govt change = new row with `effective_from`).
| Table | Key columns |
|---|---|
| `ref_states` | id,code(2),gst_code,name,ut bool |
| `st_epf_rules` | company_id,effective_from/to,ee_rate 12,er_rate 12,eps_rate 8.33,epf_ac01_rate 3.67,admin_rate 0.5,edli_rate 0.5,wage_ceiling 15000,restrict_to_ceiling bool,vpf_allowed,establishment_code,est_pf_no |
| `st_esic_rules` | company_id,effective_from/to,ee_rate 0.75,er_rate 3.25,wage_ceiling 21000,disabled_ceiling 25000,est_code,contribution_period rules (Apr–Sep/Oct–Mar lock) |
| `st_pt_slabs` | company_id?,state_id,effective_from/to,gender enum(all,m,f),from_amt,to_amt,monthly_amt,feb_amt NULL (annual adj),frequency enum(monthly,quarterly,half_yearly,yearly),area_id NULL |
| `st_lwf_rules` | state_id,effective_from/to,ee_amt,er_amt,calc enum(fixed,pct),pct_cap,frequency enum(monthly,half_yearly,yearly),deduct_months int[],wage_ceiling |
| `st_bonus_rules` | company_id,effective_from/to,min_pct 8.33,max_pct 20,wage_ceiling 7000,min_wage_calc_base,eligibility_days 30,pay_month,state_id NULL |
| `st_min_wage` | state_id,area_id,skill enum(unskilled,semi,skilled,highly),effective_from/to,monthly,daily |
| `st_gratuity_rules` | effective_from/to,days 15,divisor 26,min_years 5,max_amt 2000000 |
| `tax_regimes` | code(old,new),fy |
| `tax_slabs` | fy,regime,age_band enum(<60,60-80,80+),from_amt,to_amt,rate,effective_from/to |
| `tax_settings` | fy,regime,std_deduction,rebate_87a_limit,rebate_amt,surcharge_slabs JSONB,cess_pct 4 |
| `tax_sections` | fy,section(80C,80D,24b,HRA…),max_limit,regime_allowed |
| `emp_tax_declarations` | employee_id,fy,regime,status enum(draft,submitted,verified,rejected),submitted_at,verified_by |
| `emp_tax_declaration_items` | declaration_id,section,description,declared_amt,verified_amt,file_id |
| `tds_challans` | fy,month,bsr,serial,amount,paid_on ; `tds_deductions` view over payroll |

### 2.4 Employees (`emp_`)
| Table | Columns |
|---|---|
| `emp_employees` | company_id,emp_code UQ(company,emp_code),first/middle/last_name,gender,dob,marital,blood_group,nationality,email_work,email_personal,phone,emergency_name/phone/relation,designation_id,department_id,project_id,location_id,branch_id,area_id,employee_type_id,reporting_to FK emp_employees,shift_id,leave_policy_id,doj,probation_end,confirmation_date,status enum(onboarding,active,on_notice,suspended,absconding,exited),photo_file_id,current_address,permanent_address,S |
| `emp_kyc` | employee_id,pan,aadhaar_enc(+last4),dl_no,dl_expiry,passport_no,passport_expiry,voter_id,uan,esic_ip_no,verified_at,verified_by | sensitive cols encrypted (pgcrypto/app AES-GCM, key in env) ; aadhaar never logged; mask in API |
| `emp_bank_accounts` | employee_id,bank,account_no_enc,ifsc,holder_name,is_primary,payment_mode enum(neft,cash,cheque) |
| `emp_statutory` | employee_id,pf_applicable,uan,pf_no,vpf_pct,esi_applicable,esi_no,pt_applicable,pt_state_id,lwf_applicable,bonus_applicable,gratuity_applicable,tax_regime |
| `emp_education`,`emp_experience`,`emp_family` | child rows (employee_id,...) |
| `emp_documents` | employee_id,doc_type_id,file_id,doc_no,expiry,verified,visibility enum(admin,supervisor,self) |
| `emp_assignments` | employee_id,department_id,designation_id,project_id,location_id,branch_id,supervisor_id,effective_from,effective_to,reason enum(joining,transfer,promotion,demotion,reorg) — **history; current row mirrored to emp_employees** |
| `emp_transfers`,`emp_promotions` | employee_id,from/to FKs,effective_date,letter_file_id,approved_by,status |
| `emp_exits` | employee_id,resignation_date,lwd,notice_days,reason,type enum(resign,terminate,retire,abscond,death),status enum(initiated,clearance,fnf_pending,settled,closed),exit_interview JSONB |
| `emp_exit_clearances` | exit_id,dept,item,cleared_by,cleared_at,recovery_amt (uniform/assets/loan) |
| `emp_status_history` | employee_id,from_status,to_status,at,by,reason |
| `emp_supervisor_map` | supervisor_user_id,employee_id,effective_from/to (alt to scopes) |

### 2.5 Attendance
| Table | Columns |
|---|---|
| `att_punches` | company_id,employee_id,punch_type enum(in,out),punched_at timestamptz,source enum(web,admin,regularization,system),lat,lng,ip,device,photo_file_id,client_ts,**partition by month** ; IX(employee_id,punched_at desc) |
| `att_sessions` | **one row per check-in→check-out**: company_id,employee_id,check_in_at,check_out_at NULL,business_date,shift_id,state enum(open,closed,auto_absent,regularized),deadline_at = check_in_at + auto_absent_hours,reminder_sent_at,auto_marked_at ; **partial IX (deadline_at) WHERE state='open'** ← 24h monitor hot path ; UQ(employee_id) WHERE state='open' |
| `att_daily` | company_id,employee_id,business_date,shift_id,first_in,last_out,worked_min,late_min,early_out_min,ot_min,status enum(P,A,HD,L,WO,H,CO,LWP,AA(auto-absent)),leave_application_id,is_late,is_missing_punch,source_session_id,locked bool, UQ(employee_id,business_date), partition by year |
| `att_regularizations` | employee_id,business_date,req_in,req_out,reason,status enum(pending,approved,rejected,cancelled),approver_id,decided_at,remarks → workflow |
| `att_overtime` | employee_id,business_date,ot_min,rate_mult,status,approved_by,payroll_run_id |
| `att_monthly_summary` | employee_id,month,present,absent,half,leave,wo,holiday,lwp,ot_min,payable_days,locked,locked_by — snapshot at payroll |
| `att_auto_absent_log` | session_id,employee_id,check_in_at,deadline_at,marked_at,reason,prev_status,new_status,corrected_by,corrected_at,correction_reason |
| `att_period_locks` | month,locked_at,locked_by |

### 2.6 Notifications & scheduler
| Table | Columns |
|---|---|
| `ntf_templates` | event_type,channel,subject,body_tmpl,locale |
| `ntf_notifications` | recipient_user_id,event_type,title,body,entity_type,entity_id,**dedup_key UQ(company,dedup_key)**,read_at,created_at (in-app) |
| `ntf_email_log` | notification_id,to_email,template,status enum(queued,sent,failed,bounced,suppressed),attempts,last_error,sent_at,**trigger_entity_type,trigger_entity_id,trigger_event** (attendance event that caused it — spec) |
| `ntf_suppressions` | email,reason |
| `sys_outbox` | id,topic,payload JSONB,created_at,claimed_at,published_at,attempts,next_attempt_at,failed_at + partial IX |
| `sys_dlq` | subject,payload,received_at,replayed_at |
| `sys_scheduled_runs` | job_name,company_id NULL,period_key,started_at,finished_at,status,stats JSONB, UQ(job_name,company_id,period_key) → idempotent cron |

### 2.7 Leave
| Table | Columns |
|---|---|
| `lv_policies` / `lv_policy_types` | policy→type allocation (days/yr,accrual) |
| `lv_balances` | employee_id,leave_type_id,year,opening,accrued,used,encashed,adjusted,lapsed,closing(generated) UQ(emp,type,year) |
| `lv_ledger` | employee_id,leave_type_id,txn_date,txn_type enum(accrual,debit,credit,cancel,encash,lapse,carry,adjust),qty,ref_type,ref_id,balance_after — **append-only; balance = SUM** |
| `lv_applications` | employee_id,leave_type_id,from_date,to_date,from_half,to_half,days,reason,doc_file_id,status enum(draft,pending,approved,rejected,cancelled,cancel_pending),approver_id,decided_at,remarks |
| `lv_application_days` | application_id,date,day_fraction — expands to calendar |
| `lv_encashments` | employee_id,leave_type_id,days,rate_basis,amount,status,payroll_run_id |

### 2.8 Payroll
| Table | Columns |
|---|---|
| `pay_salary_structures` | code,name,description |
| `pay_structure_heads` | structure_id,head_id,calc_type,amount,pct,base_head_id,formula_id,order |
| `pay_employee_salary` | **salary fixation**: employee_id,structure_id,ctc_annual,gross_monthly,effective_from,effective_to,basis enum(employee,project,location,department,branch,designation,area),revision_reason,approved_by ; EXCLUDE overlap per employee |
| `pay_employee_salary_heads` | employee_salary_id,head_id,amount |
| `pay_fixation_rules` | scope_type enum(project,location,department,branch,designation,area,employee_type),scope_ref_id,structure_id,min/max amount,priority — resolves default salary by scope (priority order) |
| `pay_periods` | company_id,year,month,from_date,to_date,status enum(open,processing,review,approved,paid,locked) UQ(year,month) |
| `pay_runs` | period_id,run_no,filter_scope JSONB,status enum(draft,calculating,calculated,approved,posted,cancelled),initiated_by,approved_by,totals JSONB,calc_version,rules_snapshot JSONB |
| `pay_run_employees` | run_id,employee_id,payable_days,lop_days,gross,total_earn,total_ded,net,employer_cost,pf_ee,pf_er,eps,esi_ee,esi_er,pt,lwf_ee,lwf_er,tds,bonus,status,hold bool,hold_reason |
| `pay_run_lines` | run_employee_id,head_id,kind enum(earning,deduction,employer,reimb),amount,formula_trace JSONB (explainability) |
| `pay_adjustments` | employee_id,period_id,head_id,amount,type,reason,status,approved_by (one-off allowances/deductions/arrears) |
| `pay_bonus_incentives` | employee_id,type enum(statutory_bonus,incentive,ex_gratia),period/fy,amount,status,payroll_run_id |
| `pay_payslips` | run_employee_id,employee_id,period_id,file_id,generated_at,published_at,viewed_at,payslip_no UQ |
| `pay_bank_advice` | run_id,file_id,format(neft csv) |
| `pay_statutory_returns` | type enum(epf_ecr,esi,pt,lwf,tds_24q,bonus),period,file_id,total,status,generated_at |
| `pay_annual_statements` | employee_id,fy,file_id (Form 16 / annual salary stmt) |

### 2.9 Loans, advances, expenses
| Table | Columns |
|---|---|
| `ln_loans` | employee_id,advance_head_id,type enum(loan,salary_advance),principal,interest_pct,installments,emi,start_period,status enum(applied,approved,rejected,disbursed,closing,closed,written_off),approved_by,disbursed_at |
| `ln_schedule` | loan_id,seq,due_period,principal,interest,emi,paid_amt,status,payroll_run_id |
| `ln_txns` | loan_id,type(disburse,recovery,prepay,adjust),amount,at,ref |
| `exp_claims` | employee_id,claim_no,category(program/travel…),program_id NULL,from/to date,total,status enum(draft,submitted,l1_approved,approved,rejected,paid,cancelled),payroll_run_id/paid_via |
| `exp_claim_items` | claim_id,category_id,date,description,qty/km,rate,amount,approved_amount,receipt_file_id,from_loc,to_loc |
| `exp_programs` | code,name,start/end,project_id,budget |
| `exp_program_advances` | program_id,employee_id,category_id,amount,issued_on,mode,status |
| `exp_advance_adjustments` | advance_id,claim_id,amount,balance_after — settle advance vs actual; excess recover/refund |
| `exp_reimbursements` | claim_id,amount,payroll_run_id|paid_on,mode |

### 2.10 Performance
`perf_cycles`(name,from,to,status) · `perf_templates`(competencies/KRAs JSONB, weights) · `perf_goals`(employee_id,cycle_id,title,target,weight,progress,status) · `perf_reviews`(employee_id,cycle_id,reviewer_id,self_score,mgr_score,final_score,rating,status enum(draft,self,manager,calibrated,published)) · `perf_review_items`(review_id,goal/competency,score,comment) · `perf_feedback`(employee_id,from_user_id,type,text,visibility).

### 2.11 Insurance
`ins_policies` (→ `m_insurance_plans`) · `ins_enrollments`(employee_id,plan_id,sum_insured,premium,employee_share,employer_share,start,end,status) · `ins_dependents`(enrollment_id,name,relation,dob) · `ins_claims`(enrollment_id,amount,status,file_id) · premium deduction via `pay_adjustments`/head.

### 2.12 Full & final
`fnf_settlements`(exit_id,employee_id,lwd,status enum(draft,calculated,approved,paid),notice_shortfall_days,gross_payable,gross_recovery,net,calc_snapshot JSONB,approved_by,paid_on) · `fnf_items`(fnf_id,kind enum(salary_arrears,leave_encash,gratuity,bonus,notice_recovery,loan_recovery,advance_recovery,uniform_recovery,expense_due,other),amount,source_ref_type,source_ref_id,formula_trace JSONB). Calc from masters (leave encash rate, gratuity rule, notice period from `m_employee_types`).

### 2.13 Uniform & inventory (`inv_`)
| Table | Columns |
|---|---|
| `inv_gst_rates` | company_id?,code,name,cgst,sgst,igst,cess,effective_from/to (GST master) |
| `ref_hsn_sac` | code,description,default_gst_rate |
| `inv_item_groups` | code,name |
| `inv_item_categories` | group_id,code,name |
| `inv_items` | category_id,code,name,type enum(uniform,accessory,ppe,other),hsn_code,gst_rate_id,uom,size_applicable,sizes JSONB,replacement_cycle_days,reorder_level,standard_cost,sale_price,is_active |
| `inv_item_variants` | item_id,size,sku UQ |
| `inv_stores` | code,name,location_id |
| `inv_parties` | type enum(supplier,customer),name,gstin,state_id,address,phone |
| `inv_purchases`/`inv_purchase_lines` | party_id,invoice_no,date,store_id,taxable,cgst,sgst,igst,total,status ; line: variant_id,qty,rate,gst_rate_id,tax,amount |
| `inv_sales`/`inv_sale_lines` | (certain cases) customer/employee,invoice_no,… |
| `inv_stock_ledger` | **append-only**: store_id,variant_id,txn_date,txn_type enum(purchase,issue,return,exchange_in,exchange_out,sale,damage,loss,adjust,opening),qty_in,qty_out,rate,ref_type,ref_id,balance_after ; IX(variant,store,txn_date) |
| `inv_stock_balance` | store_id,variant_id,qty (maintained by trigger/tx; verified vs ledger nightly) |
| `inv_employee_sizes` | employee_id,item_category_id,size,fit_note |
| `inv_entitlements` | designation_id/employee_type_id/project_id,item_id,qty,cycle_days,deduct_on_loss |
| `inv_allocations` | employee_id,item_variant_id,qty,issue_date,issued_by,next_replacement_date,status enum(pending,issued,acknowledged,returned,replaced,lost,damaged),ack_at,ack_by,store_id,stock_ledger_id |
| `inv_replacement_requests` | employee_id,allocation_id,reason,status enum(pending,approved,rejected,issued),decided_by |
| `inv_returns` | allocation_id,qty,return_date,condition,action enum(restock,scrap,exchange) |
| `inv_damage_loss` | allocation_id,type,qty,date,reason,recoverable,recovery_amt,approved_by |
| `inv_deductions` | employee_id,allocation_id,amount,installments,status,approved_by,payroll_run_id (authorised only) |
| `inv_vouchers` | type enum(receipt,payment,adjustment),mode(invoice_wise,general),party_id,amount,date,ref_invoice_id,narration |
| `inv_ledger_accounts` | party/account ledger entries: party_id,date,voucher_id,debit,credit,balance |

Reports (views/materialised): ledger, receipts stmt, payments stmt, stock stmt (date range via params), distribution, pending allocation.

### 2.14 Common
| Table | Columns |
|---|---|
| `sys_files` | company_id,bucket,object_key UQ,original_name,mime,size,sha256,uploaded_by,entity_type,entity_id,scan_status,created_at (MinIO metadata; presigned URLs) |
| `wf_definitions` | company_id,entity_type(leave,regularization,expense,loan,replacement,perf,…),steps JSONB(level,approver_type enum(supervisor,dept_head,role,user),sla_hours),active |
| `wf_requests` | entity_type,entity_id,requester_id,current_step,status enum(pending,approved,rejected,cancelled),created_at |
| `wf_actions` | request_id,step,actor_id,action enum(approve,reject,return,delegate),remarks,at |
| `hr_announcements` | title,body,audience JSONB,publish_at,expires_at,file_id |
| `hr_tickets` / `hr_ticket_msgs` | employee_id,category,subject,status,assigned_to ; messages |
| `sys_settings` | company_id,key,value JSONB UQ(company,key) |
| `sys_export_jobs` | user_id,report,params,format(xlsx,pdf),status,file_id |
| `sys_idempotency` | key,request_hash,response,expires_at |

## 3. Audit logging (spec: every create/edit/delete, who/when/action/record/old+new)
```sql
CREATE TABLE audit_log (
  id uuid DEFAULT uuidv7(), company_id uuid NOT NULL,
  occurred_at timestamptz NOT NULL DEFAULT now(),
  actor_user_id uuid, actor_role text, actor_type enum('user','system','scheduler'),
  action text NOT NULL,            -- create|update|delete|restore|login|approve|reject|export|auto_absent|correct...
  entity_type text NOT NULL, entity_id text NOT NULL,
  old_values jsonb, new_values jsonb, changed_fields text[],
  reason text, ip inet, user_agent text, request_id text, source text, -- api|worker|trigger
  PRIMARY KEY (id, occurred_at)
) PARTITION BY RANGE (occurred_at);   -- monthly, pg_partman/cron-created
```
- Written **in-tx** by generic trigger `audit_trigger()` on all business tables (`to_jsonb(OLD/NEW)` diff; actor from `current_setting('app.user_id')`, set per tx with `set_config`). Guarantees no unaudited write path (P7). Service-level `reason` set via `set_config('app.audit_reason')`.
- Sensitive cols (aadhaar, bank no, password_hash, mfa) masked in diff via per-table redaction list.
- `REVOKE UPDATE, DELETE, TRUNCATE ON audit_log FROM hrms_app`; tamper-evidence optional: `prev_hash/row_hash` chain (A15).
- IX: (company_id,occurred_at desc), (company_id,entity_type,entity_id,occurred_at desc), (company_id,actor_user_id,occurred_at desc), (company_id,action,occurred_at desc); BRIN on occurred_at.
- Retention: ≥8 yrs (statutory); detach/archive old partitions to MinIO parquet/csv.
- Separate `att_auto_absent_log` retains domain detail; also emits audit_log row (action=`auto_absent`, reason `NO_CHECKOUT_24H`).
- UI: filter by user/entity/action/date; export.

## 4. Key invariants & constraints
- `att_sessions` single open session per employee (partial UQ).
- `att_daily` / `att_monthly_summary` immutable once `pay_periods.status ≥ approved` (trigger raises; correction → reopen w/ audit).
- `lv_ledger` append-only; `lv_balances` derived/refreshed in same tx.
- `pay_runs` rules snapshot stored → reproducible payslips after govt rate changes.
- `inv_stock_ledger` append-only; stock cannot go negative (CHECK on balance in tx / deferred trigger).
- `emp_employees.emp_code` generated in tx using `m_designations.emp_id_seq FOR UPDATE`.
- GSTIN format + state-code match; PAN regex `^[A-Z]{5}[0-9]{4}[A-Z]$`; IFSC `^[A-Z]{4}0[A-Z0-9]{6}$`; UAN 12 digits.
- Effective-date ranges non-overlapping (EXCLUDE) for statutory/salary/assignment tables.
- FK `ON DELETE RESTRICT` default; soft delete only; hard delete via purge job after retention.

## 5. Index strategy
- Every FK; `company_id` leading in composite indexes (RLS + filter).
- Hot: `att_daily(company_id,business_date)`, `att_daily(employee_id,business_date)`, `att_sessions(deadline_at) WHERE state='open'`, `lv_applications(approver_id,status)`, `wf_requests(status,current_step)`, `pay_run_employees(run_id)`, `ntf_notifications(recipient_user_id,read_at)`, `emp_employees(company_id,status)`, trigram `gin_trgm_ops` on name/emp_code/email for search, `sys_outbox(next_attempt_at) WHERE published_at IS NULL AND failed_at IS NULL`.
- Partitioning: `att_punches` (month), `att_daily` (year), `audit_log` (month), `iam_login_events` (month).
- Extensions: `pgcrypto, citext, pg_trgm, btree_gist, uuid-ossp|uuidv7, pg_partman(optional)`.

## 6. Security / data protection
- App-level AES-GCM envelope for Aadhaar, bank a/c, PAN optional; keys in env/secret; `last4` kept for display.
- Password argon2id; lockout counters; reset tokens hashed.
- Supervisor scope enforced twice: query predicate from `iam_user_scopes` + RLS `app.company_id`. Employee: `employee_id = current employee` predicate in every self-service query.
- Backups: `pg_dump` nightly + WAL; restore drill in plan.

## 7. Module → table coverage map
| Spec module | Tables |
|---|---|
| Company signup/GST | companies, company_gst_registrations, company_signups |
| Masters | §2.2 |
| Statutory/TDS | §2.3 |
| Employee mgmt | §2.4 |
| Attendance + reminders + auto-absent | §2.5, §2.6 |
| Payroll/statutory calc | §2.3, §2.8 |
| Leave | §2.7 |
| Loan/advance/expense/program | §2.9 |
| Performance | §2.10 |
| Insurance | §2.11 |
| F&F/exit | §2.4 exits, §2.12 |
| Uniform/inventory/GST | §2.13 |
| Audit/workflow/files/notifications | §2.6, §2.14, §3 |
| RBAC/auth | §2.1 |

Est. ~170 tables. DDL authored per-module in migrations during M1–M4 (see PROJECT_PLAN).


## Implemented schema (identity 000001-000002, workforce 000001, time 000001-000002) - deltas from the catalogue above
The catalogue is the long-range design; what is actually built differs as follows.

| Area | As built |
|---|---|
| Tenancy | Every tenant table: `company_id`, RLS ENABLE+FORCE, policy `app_is_platform() OR company_id = app_company_id()`. Child tables use composite FKs `(company_id, id)` so a row can never point at another tenant's master. |
| Users (D1, D3) | Single `users` table (`company_id NULL` = PLATFORM_ADMIN); email/mobile/employee_code all optional but at least one required; unique per company. `must_change_password`, TOTP columns, lockout counters. |
| Companies (D1) | `legal_name`, `trade_name`, GSTIN/PAN/state CHECKs (PAN = GSTIN[3:12]), GST certificate object key, status `DRAFT/PENDING_APPROVAL/ACTIVE/REJECTED/SUSPENDED`, `employee_id_template`, `employee_id_reset_yearly`, `auto_absent_hours` (default 24), `checkout_reminder_hours` (default 22). |
| Employee ID (D4) | `employee_id_sequences(company_id, scope_key, year, next_val)`; `scope_key` is the rendered template without the sequence; `year = 0` unless reset yearly. Replaces the per-designation counter. |
| Masters | `departments`, `designations` (`id_prefix` feeds `{DESG}`), `locations` (`capture_gps`, D10), `shifts` (`is_overnight` generated, `weekly_off smallint[]`). |
| Employees | `employees` linked 1:1 to `users`; status `ACTIVE/ON_NOTICE/SUSPENDED/EXITED` with `exit_date` CHECK; `supervisor_id` self-FK, cycle-checked in the service. |
| Attendance (D10, D11) | `att_sessions` (state `OPEN/CLOSED/AUTO_ABSENT/REGULARIZED`, `deadline_at`/`reminder_at` fixed at check-in, partial unique index = one open session per employee, partial index on `deadline_at WHERE state='OPEN'` for the monitor), `att_daily` (`PRESENT/HALF_DAY/ABSENT/AUTO_ABSENT`), `att_regularizations`, `att_auto_absent_log`. No selfie/geofence columns. |
| Leave | `leave_types` (tracked/unlimited, `YEARLY`/`MONTHLY`/`NONE` accrual, carry cap, sandwich flag), `holidays` (`PUBLIC` charged to nobody, `OPTIONAL` informational; company-wide or per location), `leave_applications`, `leave_days` (one row per half-day slot; partial unique index prevents overlap), `leave_ledger` (append-only, balance = SUM(qty); partial unique index on grant rows makes accrual idempotent). `att_day_status` gained `LEAVE`. `seed_default_leave_types(company)` runs on approval. |
| Audit | `audit_logs` append-only (trigger + no UPDATE/DELETE grant), written in the same transaction as the change. |
| Outbox | `outbox_events` -> NATS JetStream (`Nats-Msg-Id` dedupe). |

Still to design when their modules start: payroll and statutory masters (D5-D9), loans/expenses, inventory (D13-D14), pay-cycle settings, notification matrix table (D12 defaults are currently code constants).
