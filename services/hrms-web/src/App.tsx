import { Navigate, Route, Routes, useLocation } from 'react-router-dom'
import { AppShell } from '@/components/layout/AppShell'
import { RoleGuard } from '@/components/layout/RoleGuard'
import { PageLoader } from '@/components/ui/Skeleton'
import { useAuth } from '@/lib/auth/AuthContext'
import { ROLE_HOME } from '@/lib/auth/roles'
import { AttendancePolicyPage } from '@/pages/admin/AttendancePolicyPage'
import { EmployeeFormPage } from '@/pages/admin/EmployeeFormPage'
import { EmployeeListPage } from '@/pages/admin/EmployeeListPage'
import { HolidaysPage } from '@/pages/admin/HolidaysPage'
import { LeaveTypesPage } from '@/pages/admin/LeaveTypesPage'
import { ProjectsPage } from '@/pages/admin/ProjectsPage'
import { DepartmentsPage, DesignationsPage, LocationsPage, ShiftsPage } from '@/pages/admin/MasterPages'
import { ChangePasswordPage } from '@/pages/auth/ChangePasswordPage'
import { ForgotPasswordPage } from '@/pages/auth/ForgotPasswordPage'
import { LoginPage } from '@/pages/auth/LoginPage'
import { SignupWizard } from '@/pages/auth/SignupWizard'
import { TotpSetupPage } from '@/pages/auth/TotpSetupPage'
import { EmployeeDashboard, ManagerDashboard } from '@/pages/shared/Dashboards'
import { MyAttendancePage } from '@/pages/employee/MyAttendancePage'
import { MyLeavePage } from '@/pages/employee/MyLeavePage'
import { CompaniesPage } from '@/pages/platform/CompaniesPage'
import { PlatformDashboard } from '@/pages/platform/PlatformDashboard'
import { ApprovalsPage } from '@/pages/shared/ApprovalsPage'
import { ProfilePage } from '@/pages/shared/ProfilePage'
import { TeamAttendancePage } from '@/pages/shared/TeamAttendancePage'
import { PayrollSetupPage } from '@/pages/payroll/PayrollSetupPage'
import { SalaryFixationPage } from '@/pages/payroll/SalaryFixationPage'
import { PayrollRunsPage, RunDetailPage } from '@/pages/payroll/PayrollRunsPage'
import { RetroAdjustmentsPage } from '@/pages/payroll/RetroAdjustmentsPage'
import { AttendanceImportPage } from '@/pages/admin/AttendanceImportPage'
import { TdsQueuePage } from '@/pages/payroll/TdsQueuePage'
import { MyPayslipsPage, MySalaryPage } from '@/pages/payroll/MyPayrollPages'
import { InventoryMastersPage } from '@/pages/inventory/MastersPage'
import { InventoryStockPage } from '@/pages/inventory/StockPage'
import { InventoryIssuePage } from '@/pages/inventory/IssuePage'
import { InventoryRequestsPage } from '@/pages/inventory/RequestsPage'
import { InventoryVouchersPage } from '@/pages/inventory/VouchersPage'
import { InventoryStatementsPage } from '@/pages/inventory/StatementsPage'
import { MyUniformsPage } from '@/pages/inventory/MyUniformsPage'
import { TeamPage } from '@/pages/supervisor/TeamPage'
import { FinanceHeadsPage } from '@/pages/finance/HeadsPage'
import { LoanQueuePage } from '@/pages/finance/LoanQueuePage'
import { ExpenseQueuePage } from '@/pages/finance/ExpenseQueuePage'
import { TeamFinancePage } from '@/pages/finance/TeamFinancePage'
import { MyLoansPage } from '@/pages/finance/MyLoansPage'
import { MyExpensesPage } from '@/pages/finance/MyExpensesPage'
import { PerformanceCyclesPage, MyPerformancePage, TeamPerformancePage } from '@/pages/people/PerformancePages'
import { InsuranceAdminPage, MyInsurancePage } from '@/pages/people/InsurancePages'
import { AnnouncementsAdminPage, AnnouncementFeedPage, TicketInboxPage, MyTicketsPage, MyDocumentsPage, DocumentVaultPage } from '@/pages/people/SupportPages'
import { FnfPage } from '@/pages/people/FnfPage'
import { StatutoryReportsPage } from '@/pages/payroll/ReportsPage'
import { BulkImportPage } from '@/pages/admin/BulkImportPage'
import { UsersRolesPage } from '@/pages/admin/UsersRolesPage'
import { AuditLogPage } from '@/pages/admin/AuditLogPage'

function Home() {
  const { status, user } = useAuth()
  if (status === 'booting') return <PageLoader />
  return <Navigate to={user ? ROLE_HOME[user.role] : '/login'} replace />
}

/** The role's approvals page; signed out, the address is kept so that sign-in returns to it. */
function Approvals({ tab }: { tab?: 'reg' }) {
  const { user, status } = useAuth()
  const loc = useLocation()
  if (status === 'booting') return <PageLoader />
  if (!user) return <Navigate to="/login" replace state={{ from: loc.pathname }} />
  const base = user.role === 'COMPANY_ADMIN' ? '/admin/approvals' : user.role === 'SUPERVISOR' ? '/supervisor/approvals' : null
  return <Navigate to={base ? `${base}${tab ? `?tab=${tab}` : ''}` : ROLE_HOME[user.role]} replace />
}

export function App() {
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      <Route path="/forgot-password" element={<ForgotPasswordPage />} />
      <Route path="/signup" element={<SignupWizard />} />
      <Route element={<RoleGuard />}>
        <Route path="/change-password" element={<ChangePasswordPage />} />
        <Route path="/totp-setup" element={<TotpSetupPage />} />
      </Route>

      <Route element={<RoleGuard><AppShell /></RoleGuard>}>
        {/* paths used in notification e-mails; the reader's role decides the page */}
        <Route path="/leave/approvals" element={<Approvals />} />
        <Route path="/attendance/regularizations" element={<Approvals tab="reg" />} />

        <Route element={<RoleGuard roles={['PLATFORM_ADMIN']} />}>
          <Route path="/platform" element={<PlatformDashboard />} />
          <Route path="/platform/companies" element={<CompaniesPage />} />
          <Route path="/platform/companies/:id" element={<CompaniesPage />} />
        </Route>

        <Route element={<RoleGuard roles={['COMPANY_ADMIN']} />}>
          <Route path="/admin" element={<ManagerDashboard base="/admin" />} />
          <Route path="/admin/masters/departments" element={<DepartmentsPage />} />
          <Route path="/admin/masters/designations" element={<DesignationsPage />} />
          <Route path="/admin/masters/locations" element={<LocationsPage />} />
          <Route path="/admin/masters/projects" element={<ProjectsPage />} />
          <Route path="/admin/masters/shifts" element={<ShiftsPage />} />
          <Route path="/admin/masters/holidays" element={<HolidaysPage />} />
          <Route path="/admin/masters/attendance-policy" element={<AttendancePolicyPage />} />
          <Route path="/admin/employees" element={<EmployeeListPage />} />
          <Route path="/admin/employees/new" element={<EmployeeFormPage />} />
          <Route path="/admin/employees/:id" element={<ProfilePage />} />
          <Route path="/admin/employees/:id/edit" element={<EmployeeFormPage />} />
          <Route path="/admin/attendance" element={<TeamAttendancePage title="Attendance" />} />
          <Route path="/admin/attendance/import" element={<AttendanceImportPage />} />
          <Route path="/admin/approvals" element={<ApprovalsPage />} />
          <Route path="/admin/leave-types" element={<LeaveTypesPage />} />
          <Route path="/admin/payroll/setup" element={<PayrollSetupPage />} />
          <Route path="/admin/payroll/salary" element={<SalaryFixationPage />} />
          <Route path="/admin/payroll/runs" element={<PayrollRunsPage />} />
          <Route path="/admin/payroll/runs/:id" element={<RunDetailPage />} />
          <Route path="/admin/payroll/retro" element={<RetroAdjustmentsPage />} />
          <Route path="/admin/payroll/tds" element={<TdsQueuePage />} />
          <Route path="/admin/inventory/masters" element={<InventoryMastersPage />} />
          <Route path="/admin/inventory/stock" element={<InventoryStockPage />} />
          <Route path="/admin/inventory/issue" element={<InventoryIssuePage />} />
          <Route path="/admin/inventory/requests" element={<InventoryRequestsPage />} />
          <Route path="/admin/inventory/vouchers" element={<InventoryVouchersPage />} />
          <Route path="/admin/inventory/statements" element={<InventoryStatementsPage />} />
          <Route path="/admin/finance/heads" element={<FinanceHeadsPage />} />
          <Route path="/admin/finance/loans" element={<LoanQueuePage />} />
          <Route path="/admin/finance/expenses" element={<ExpenseQueuePage />} />
          <Route path="/admin/performance" element={<PerformanceCyclesPage />} />
          <Route path="/admin/insurance" element={<InsuranceAdminPage />} />
          <Route path="/admin/announcements" element={<AnnouncementsAdminPage />} />
          <Route path="/admin/tickets" element={<TicketInboxPage />} />
          <Route path="/admin/documents" element={<DocumentVaultPage />} />
          <Route path="/admin/fnf" element={<FnfPage />} />
          <Route path="/admin/payroll/reports" element={<StatutoryReportsPage />} />
          <Route path="/admin/employees/import" element={<BulkImportPage />} />
          <Route path="/admin/users" element={<UsersRolesPage />} />
          <Route path="/admin/audit" element={<AuditLogPage />} />
        </Route>

        <Route element={<RoleGuard roles={['SUPERVISOR']} />}>
          <Route path="/supervisor" element={<ManagerDashboard base="/supervisor" />} />
          <Route path="/supervisor/team" element={<TeamPage />} />
          <Route path="/supervisor/team/:id" element={<ProfilePage base="/supervisor/team" />} />
          <Route path="/supervisor/attendance" element={<TeamAttendancePage />} />
          <Route path="/supervisor/approvals" element={<ApprovalsPage />} />
          <Route path="/supervisor/finance" element={<TeamFinancePage />} />
          <Route path="/supervisor/performance" element={<TeamPerformancePage />} />
        </Route>

        <Route element={<RoleGuard roles={['EMPLOYEE', 'SUPERVISOR']} />}>
          <Route path="/employee" element={<EmployeeDashboard />} />
          <Route path="/employee/attendance" element={<MyAttendancePage />} />
          <Route path="/employee/leave" element={<MyLeavePage />} />
          <Route path="/employee/profile" element={<ProfilePage self />} />
          <Route path="/employee/payslips" element={<MyPayslipsPage />} />
          <Route path="/employee/salary" element={<MySalaryPage />} />
          <Route path="/employee/uniforms" element={<MyUniformsPage />} />
          <Route path="/employee/loans" element={<MyLoansPage />} />
          <Route path="/employee/expenses" element={<MyExpensesPage />} />
          <Route path="/employee/performance" element={<MyPerformancePage />} />
          <Route path="/employee/insurance" element={<MyInsurancePage />} />
          <Route path="/employee/documents" element={<MyDocumentsPage />} />
          <Route path="/employee/announcements" element={<AnnouncementFeedPage />} />
          <Route path="/employee/tickets" element={<MyTicketsPage />} />
        </Route>
      </Route>

      <Route path="/" element={<Home />} />
      <Route path="*" element={<Home />} />
    </Routes>
  )
}
