package justworks

import "context"

// Legacy schema names remain aliases after the API's schema naming cleanup.
type CompanyIDString = CompanyID
type MemberIDString = MemberID
type DepartmentIDString = DepartmentID
type OfficeIDString = OfficeID
type CursorString = Cursor
type DateString = string
type DateTimeString = string
type TimeOffPolicy = TimeOffPolicyListItem
type TimeOffBalance = TimeOffBalanceReport

// Update updates a member while preserving the original v1 empty response type.
// Use UpdateAndGet to read the member returned by the current API.
func (s *MembersService) Update(ctx context.Context, memberID string, body UpdateMemberByIDRequest) (*Response[struct{}], error) {
	return call[struct{}](ctx, s.client, "PATCH", replacePath("/v1/members/{member_id}", "member_id", memberID), nil, body, true, false, []int{200})
}

// BalancesReport retrieves the first report page with the original v1 signature.
// Use BalancesReportPage or IterBalancesReportPage for paginated results.
func (s *TimeOffService) BalancesReport(ctx context.Context, reportID string) (*Response[GetTimeOffBalancesReportResponse], error) {
	return s.BalancesReportPage(ctx, reportID, nil)
}
