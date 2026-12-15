package auth

type Mask uint64

const (
	PermHROnboardingManage        Mask = 1 << 0
	PermHRSettingsView            Mask = 1 << 1
	PermHRSettingsManage          Mask = 1 << 2
	PermHRBillingView             Mask = 1 << 3
	PermHRBillingManage           Mask = 1 << 4
	PermHRUserView                Mask = 1 << 5
	PermHRUserManage              Mask = 1 << 6
	PermHRLocationView            Mask = 1 << 7
	PermHRLocationManage          Mask = 1 << 8
	PermHROrgManage               Mask = 1 << 9
	PermHREmployeeView            Mask = 1 << 10
	PermHREmployeeCreate          Mask = 1 << 11
	PermHREmployeeUpdate          Mask = 1 << 12
	PermHREmployeeExit            Mask = 1 << 13
	PermAttendanceSelfPunch       Mask = 1 << 14
	PermAttendanceTeamPunch       Mask = 1 << 15
	PermAttendanceView            Mask = 1 << 16
	PermAttendanceCorrect         Mask = 1 << 17
	PermAttendanceImport          Mask = 1 << 18
	PermAttendanceDeviceManage    Mask = 1 << 19
	PermAttendanceBiometricManage Mask = 1 << 20
	PermAttendanceScheduleManage  Mask = 1 << 21
	PermLeaveSelfApply            Mask = 1 << 22
	PermLeaveView                 Mask = 1 << 23
	PermLeaveApprove              Mask = 1 << 24
	PermLeavePolicyManage         Mask = 1 << 25
	PermPayrollView               Mask = 1 << 26
	PermPayrollRun                Mask = 1 << 27
	PermPayrollApprove            Mask = 1 << 28
	PermPayrollPay                Mask = 1 << 29
	PermPayrollComponentManage    Mask = 1 << 30
	PermPayrollSalaryManage       Mask = 1 << 31
	PermPayrollLoanFineManage     Mask = 1 << 32
	PermHRAuditView               Mask = 1 << 33
)

const (
	MaskNone   Mask = 0
	MaskHRAll  Mask = (1 << 34) - 1
)

func (m Mask) Has(p Mask) bool    { return m&p == p }
func (m Mask) HasAny(p Mask) bool { return m&p != 0 }

var permByName = map[string]Mask{
	"hr.onboarding.manage": PermHROnboardingManage, "hr.settings.view": PermHRSettingsView,
	"hr.settings.manage": PermHRSettingsManage, "hr.billing.view": PermHRBillingView,
	"hr.billing.manage": PermHRBillingManage, "hr.user.view": PermHRUserView,
	"hr.user.manage": PermHRUserManage, "hr.location.view": PermHRLocationView,
	"hr.location.manage": PermHRLocationManage, "hr.org.manage": PermHROrgManage,
	"hr.employee.view": PermHREmployeeView, "hr.employee.create": PermHREmployeeCreate,
	"hr.employee.update": PermHREmployeeUpdate, "hr.employee.exit": PermHREmployeeExit,
	"attendance.self.punch": PermAttendanceSelfPunch, "attendance.team.punch": PermAttendanceTeamPunch,
	"attendance.view": PermAttendanceView, "attendance.correct": PermAttendanceCorrect,
	"attendance.import": PermAttendanceImport, "attendance.device.manage": PermAttendanceDeviceManage,
	"attendance.biometric.manage": PermAttendanceBiometricManage, "attendance.schedule.manage": PermAttendanceScheduleManage,
	"leave.self.apply": PermLeaveSelfApply, "leave.view": PermLeaveView,
	"leave.approve": PermLeaveApprove, "leave.policy.manage": PermLeavePolicyManage,
	"payroll.view": PermPayrollView, "payroll.run": PermPayrollRun,
	"payroll.approve": PermPayrollApprove, "payroll.pay": PermPayrollPay,
	"payroll.component.manage": PermPayrollComponentManage, "payroll.salary.manage": PermPayrollSalaryManage,
	"payroll.loan_fine.manage": PermPayrollLoanFineManage, "hr.audit.view": PermHRAuditView,
}

func NamesFromMask(m Mask) []string {
	out := make([]string, 0, 12)
	for name, bit := range permByName {
		if m.Has(bit) {
			out = append(out, name)
		}
	}
	return out
}