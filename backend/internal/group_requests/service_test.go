package group_requests

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/eaguilar88/deu/internal/email"
	"github.com/eaguilar88/deu/internal/entities"
	"github.com/eaguilar88/deu/internal/group_requests/mocks"
	"github.com/eaguilar88/deu/internal/users"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"go.uber.org/zap"
)

func TestService_ApproveGroupRequest(t *testing.T) {
	type testCase struct {
		name    string
		prepare func(repoMock *mocks.MockRepository, mailMock *mocks.MockMailClient)
		wantErr bool
	}

	baseReq := entities.GroupRequest{ID: "req-1", GroupID: "1", GroupName: "Grupo Test", Status: entities.RequestStatus_UNDER_REVIEW}
	otherApproved := entities.GroupRequest{ID: "req-2", GroupID: "1", Status: entities.RequestStatus_APPROVED}
	otherPending := entities.GroupRequest{ID: "req-2", GroupID: "1", Status: entities.RequestStatus_UNDER_REVIEW}
	groupContacts := []entities.Contact{
		{Type: entities.ContactTypePhone, Value: "0212-5555555"},
		{Type: entities.ContactTypeEmail, Value: " Grupo@Example.com "},
	}
	const contactEmail = "grupo@example.com"
	const generatedEmail = "grupo_test@extension.ucv.ve"
	withEmail := func(addr string) interface{} {
		return mock.MatchedBy(func(u entities.User) bool { return u.Email == addr })
	}

	// runNotify mimics the repository: it runs the notification before "committing"
	// and propagates its error, as the real transaction would roll back.
	runNotify := func(_ context.Context, _, _ string, _ entities.User, notify func() error) (int64, error) {
		if err := notify(); err != nil {
			return -1, err
		}
		return 42, nil
	}

	tests := []testCase{
		{
			name: "last approval creates the group login with its contact email and emails original owner",
			prepare: func(repoMock *mocks.MockRepository, mailMock *mocks.MockMailClient) {
				repoMock.EXPECT().GetGroupRequestByID(mock.Anything, "req-1").Return(baseReq, nil)
				repoMock.EXPECT().GetGroupRequestsByGroupID(mock.Anything, "1").Return([]entities.GroupRequest{baseReq, otherApproved}, nil)
				repoMock.EXPECT().GetGroupByID(mock.Anything, "1").Return(entities.ExtensionGroup{ID: "1", Owner: &entities.User{ID: "owner-1"}}, nil)
				repoMock.EXPECT().GetUser(mock.Anything, "owner-1").Return(&entities.User{ID: "owner-1", Email: "owner@test.com"}, nil)
				repoMock.EXPECT().GetContactsByOwner(mock.Anything, "1", entities.OwnerTypeExtensionGroup).Return(groupContacts, nil)
				repoMock.EXPECT().ApproveGroupRequestAndActivate(mock.Anything, "req-1", "1", withEmail(contactEmail), mock.Anything).
					RunAndReturn(func(ctx context.Context, reqID, groupID string, u entities.User, notify func() error) (int64, error) {
						assert.NotEqual(t, "nolodire", u.Password)
						return runNotify(ctx, reqID, groupID, u, notify)
					})
				mailMock.EXPECT().SendTemplate(mock.Anything, "owner@test.com", email.TemplateGroupAdminCredentials, credentialsFor("Grupo Test", contactEmail)).
					Return(nil)
			},
			wantErr: false,
		},
		{
			name: "group without email contact falls back to the generated email",
			prepare: func(repoMock *mocks.MockRepository, mailMock *mocks.MockMailClient) {
				repoMock.EXPECT().GetGroupRequestByID(mock.Anything, "req-1").Return(baseReq, nil)
				repoMock.EXPECT().GetGroupRequestsByGroupID(mock.Anything, "1").Return([]entities.GroupRequest{baseReq, otherApproved}, nil)
				repoMock.EXPECT().GetGroupByID(mock.Anything, "1").Return(entities.ExtensionGroup{ID: "1", Owner: &entities.User{ID: "owner-1"}}, nil)
				repoMock.EXPECT().GetUser(mock.Anything, "owner-1").Return(&entities.User{ID: "owner-1", Email: "owner@test.com"}, nil)
				repoMock.EXPECT().GetContactsByOwner(mock.Anything, "1", entities.OwnerTypeExtensionGroup).
					Return([]entities.Contact{{Type: entities.ContactTypePhone, Value: "0212-5555555"}}, nil)
				repoMock.EXPECT().ApproveGroupRequestAndActivate(mock.Anything, "req-1", "1", withEmail(generatedEmail), mock.Anything).
					RunAndReturn(runNotify)
				mailMock.EXPECT().SendTemplate(mock.Anything, "owner@test.com", email.TemplateGroupAdminCredentials, credentialsFor("Grupo Test", generatedEmail)).
					Return(nil)
			},
			wantErr: false,
		},
		{
			name: "contacts lookup error falls back to the generated email",
			prepare: func(repoMock *mocks.MockRepository, mailMock *mocks.MockMailClient) {
				repoMock.EXPECT().GetGroupRequestByID(mock.Anything, "req-1").Return(baseReq, nil)
				repoMock.EXPECT().GetGroupRequestsByGroupID(mock.Anything, "1").Return([]entities.GroupRequest{baseReq, otherApproved}, nil)
				repoMock.EXPECT().GetGroupByID(mock.Anything, "1").Return(entities.ExtensionGroup{ID: "1", Owner: &entities.User{ID: "owner-1"}}, nil)
				repoMock.EXPECT().GetUser(mock.Anything, "owner-1").Return(&entities.User{ID: "owner-1", Email: "owner@test.com"}, nil)
				repoMock.EXPECT().GetContactsByOwner(mock.Anything, "1", entities.OwnerTypeExtensionGroup).Return(nil, errors.New("db error"))
				repoMock.EXPECT().ApproveGroupRequestAndActivate(mock.Anything, "req-1", "1", withEmail(generatedEmail), mock.Anything).
					RunAndReturn(runNotify)
				mailMock.EXPECT().SendTemplate(mock.Anything, "owner@test.com", email.TemplateGroupAdminCredentials, credentialsFor("Grupo Test", generatedEmail)).
					Return(nil)
			},
			wantErr: false,
		},
		{
			name: "contact email already in use retries with the generated email",
			prepare: func(repoMock *mocks.MockRepository, mailMock *mocks.MockMailClient) {
				repoMock.EXPECT().GetGroupRequestByID(mock.Anything, "req-1").Return(baseReq, nil)
				repoMock.EXPECT().GetGroupRequestsByGroupID(mock.Anything, "1").Return([]entities.GroupRequest{baseReq, otherApproved}, nil)
				repoMock.EXPECT().GetGroupByID(mock.Anything, "1").Return(entities.ExtensionGroup{ID: "1", Owner: &entities.User{ID: "owner-1"}}, nil)
				repoMock.EXPECT().GetUser(mock.Anything, "owner-1").Return(&entities.User{ID: "owner-1", Email: "owner@test.com"}, nil)
				repoMock.EXPECT().GetContactsByOwner(mock.Anything, "1", entities.OwnerTypeExtensionGroup).Return(groupContacts, nil)
				repoMock.EXPECT().ApproveGroupRequestAndActivate(mock.Anything, "req-1", "1", withEmail(contactEmail), mock.Anything).
					Return(int64(-1), fmt.Errorf("%w: duplicate key", users.ErrUserAlreadyExists)).Once()
				repoMock.EXPECT().ApproveGroupRequestAndActivate(mock.Anything, "req-1", "1", withEmail(generatedEmail), mock.Anything).
					RunAndReturn(runNotify).Once()
				mailMock.EXPECT().SendTemplate(mock.Anything, "owner@test.com", email.TemplateGroupAdminCredentials, credentialsFor("Grupo Test", generatedEmail)).
					Return(nil)
			},
			wantErr: false,
		},
		{
			name: "fallback retry error is propagated",
			prepare: func(repoMock *mocks.MockRepository, _ *mocks.MockMailClient) {
				repoMock.EXPECT().GetGroupRequestByID(mock.Anything, "req-1").Return(baseReq, nil)
				repoMock.EXPECT().GetGroupRequestsByGroupID(mock.Anything, "1").Return([]entities.GroupRequest{baseReq, otherApproved}, nil)
				repoMock.EXPECT().GetGroupByID(mock.Anything, "1").Return(entities.ExtensionGroup{ID: "1", Owner: &entities.User{ID: "owner-1"}}, nil)
				repoMock.EXPECT().GetUser(mock.Anything, "owner-1").Return(&entities.User{ID: "owner-1", Email: "owner@test.com"}, nil)
				repoMock.EXPECT().GetContactsByOwner(mock.Anything, "1", entities.OwnerTypeExtensionGroup).Return(groupContacts, nil)
				repoMock.EXPECT().ApproveGroupRequestAndActivate(mock.Anything, "req-1", "1", withEmail(contactEmail), mock.Anything).
					Return(int64(-1), fmt.Errorf("%w: duplicate key", users.ErrUserAlreadyExists)).Once()
				repoMock.EXPECT().ApproveGroupRequestAndActivate(mock.Anything, "req-1", "1", withEmail(generatedEmail), mock.Anything).
					Return(int64(-1), fmt.Errorf("%w: duplicate key", users.ErrUserAlreadyExists)).Once()
			},
			wantErr: true,
		},
		{
			name: "other request still pending only approves this request",
			prepare: func(repoMock *mocks.MockRepository, _ *mocks.MockMailClient) {
				repoMock.EXPECT().GetGroupRequestByID(mock.Anything, "req-1").Return(baseReq, nil)
				repoMock.EXPECT().GetGroupRequestsByGroupID(mock.Anything, "1").Return([]entities.GroupRequest{baseReq, otherPending}, nil)
				repoMock.EXPECT().ApproveGroupRequest(mock.Anything, "req-1").Return(nil)
			},
			wantErr: false,
		},
		{
			name: "fetch request error short-circuits",
			prepare: func(repoMock *mocks.MockRepository, _ *mocks.MockMailClient) {
				repoMock.EXPECT().GetGroupRequestByID(mock.Anything, "req-1").Return(entities.GroupRequest{}, errors.New("db error"))
			},
			wantErr: true,
		},
		{
			name: "approve error is propagated when other requests are pending",
			prepare: func(repoMock *mocks.MockRepository, _ *mocks.MockMailClient) {
				repoMock.EXPECT().GetGroupRequestByID(mock.Anything, "req-1").Return(baseReq, nil)
				repoMock.EXPECT().GetGroupRequestsByGroupID(mock.Anything, "1").Return([]entities.GroupRequest{baseReq, otherPending}, nil)
				repoMock.EXPECT().ApproveGroupRequest(mock.Anything, "req-1").Return(errors.New("db error"))
			},
			wantErr: true,
		},
		{
			name: "get group error short-circuits before user creation",
			prepare: func(repoMock *mocks.MockRepository, _ *mocks.MockMailClient) {
				repoMock.EXPECT().GetGroupRequestByID(mock.Anything, "req-1").Return(baseReq, nil)
				repoMock.EXPECT().GetGroupRequestsByGroupID(mock.Anything, "1").Return([]entities.GroupRequest{baseReq, otherApproved}, nil)
				repoMock.EXPECT().GetGroupByID(mock.Anything, "1").Return(entities.ExtensionGroup{}, errors.New("db error"))
			},
			wantErr: true,
		},
		{
			name: "repo transaction error prevents email from being sent",
			prepare: func(repoMock *mocks.MockRepository, _ *mocks.MockMailClient) {
				repoMock.EXPECT().GetGroupRequestByID(mock.Anything, "req-1").Return(baseReq, nil)
				repoMock.EXPECT().GetGroupRequestsByGroupID(mock.Anything, "1").Return([]entities.GroupRequest{baseReq, otherApproved}, nil)
				repoMock.EXPECT().GetGroupByID(mock.Anything, "1").Return(entities.ExtensionGroup{ID: "1", Owner: &entities.User{ID: "owner-1"}}, nil)
				repoMock.EXPECT().GetUser(mock.Anything, "owner-1").Return(&entities.User{ID: "owner-1", Email: "owner@test.com"}, nil)
				repoMock.EXPECT().GetContactsByOwner(mock.Anything, "1", entities.OwnerTypeExtensionGroup).Return(groupContacts, nil)
				repoMock.EXPECT().ApproveGroupRequestAndActivate(mock.Anything, "req-1", "1", withEmail(contactEmail), mock.Anything).
					Return(int64(-1), errors.New("db error"))
			},
			wantErr: true,
		},
		{
			name: "email send error rolls back and is propagated",
			prepare: func(repoMock *mocks.MockRepository, mailMock *mocks.MockMailClient) {
				repoMock.EXPECT().GetGroupRequestByID(mock.Anything, "req-1").Return(baseReq, nil)
				repoMock.EXPECT().GetGroupRequestsByGroupID(mock.Anything, "1").Return([]entities.GroupRequest{baseReq, otherApproved}, nil)
				repoMock.EXPECT().GetGroupByID(mock.Anything, "1").Return(entities.ExtensionGroup{ID: "1", Owner: &entities.User{ID: "owner-1"}}, nil)
				repoMock.EXPECT().GetUser(mock.Anything, "owner-1").Return(&entities.User{ID: "owner-1", Email: "owner@test.com"}, nil)
				repoMock.EXPECT().GetContactsByOwner(mock.Anything, "1", entities.OwnerTypeExtensionGroup).Return(groupContacts, nil)
				repoMock.EXPECT().ApproveGroupRequestAndActivate(mock.Anything, "req-1", "1", withEmail(contactEmail), mock.Anything).
					RunAndReturn(runNotify)
				mailMock.EXPECT().SendTemplate(mock.Anything, "owner@test.com", email.TemplateGroupAdminCredentials, credentialsFor("Grupo Test", contactEmail)).
					Return(errors.New("smtp error"))
			},
			wantErr: true,
		},
	}

	loggerMock := zap.NewNop()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repoMock := mocks.NewMockRepository(t)
			mailMock := mocks.NewMockMailClient(t)
			if tt.prepare != nil {
				tt.prepare(repoMock, mailMock)
			}
			s := NewService(repoMock, mailMock, nil, loggerMock)
			err := s.ApproveGroupRequest(context.Background(), "req-1")
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
			repoMock.AssertExpectations(t)
			mailMock.AssertExpectations(t)
		})
	}
}

func TestService_RejectGroupRequest(t *testing.T) {
	type testCase struct {
		name    string
		prepare func(repoMock *mocks.MockRepository, mailMock *mocks.MockMailClient)
		wantErr error
	}

	baseReq := entities.GroupRequest{ID: "req-1", GroupID: "1", GroupName: "Grupo Test", Faculty: entities.Faculty("Ingeniería"), Status: entities.RequestStatus_UNDER_REVIEW}
	emailContact := []entities.Contact{
		{Type: entities.ContactTypePhone, Value: "0212-5555555"},
		{Type: entities.ContactTypeEmail, Value: "grupo@example.com"},
	}
	dbErr := errors.New("db error")
	reason := "Documentación incompleta"
	rejectedData := email.GroupRequestRejectedData{GroupName: "Grupo Test", Reason: reason}

	tests := []testCase{
		{
			name: "rejection emails the group contact with the reason",
			prepare: func(repoMock *mocks.MockRepository, mailMock *mocks.MockMailClient) {
				repoMock.EXPECT().GetGroupRequestByID(mock.Anything, "req-1").Return(baseReq, nil)
				repoMock.EXPECT().RejectGroupRequest(mock.Anything, "req-1", reason).Return(nil)
				repoMock.EXPECT().GetContactsByOwner(mock.Anything, "1", entities.OwnerTypeExtensionGroup).Return(emailContact, nil)
				mailMock.EXPECT().SendTemplate(mock.Anything, "grupo@example.com", email.TemplateGroupRequestRejected, rejectedData).Return(nil)
			},
		},
		{
			name: "request not found is propagated",
			prepare: func(repoMock *mocks.MockRepository, _ *mocks.MockMailClient) {
				repoMock.EXPECT().GetGroupRequestByID(mock.Anything, "req-1").Return(entities.GroupRequest{}, ErrGroupRequestNotFound)
			},
			wantErr: ErrGroupRequestNotFound,
		},
		{
			name: "reject error is returned and no email is sent",
			prepare: func(repoMock *mocks.MockRepository, _ *mocks.MockMailClient) {
				repoMock.EXPECT().GetGroupRequestByID(mock.Anything, "req-1").Return(baseReq, nil)
				repoMock.EXPECT().RejectGroupRequest(mock.Anything, "req-1", reason).Return(dbErr)
			},
			wantErr: dbErr,
		},
		{
			name: "email send error does not fail the rejection",
			prepare: func(repoMock *mocks.MockRepository, mailMock *mocks.MockMailClient) {
				repoMock.EXPECT().GetGroupRequestByID(mock.Anything, "req-1").Return(baseReq, nil)
				repoMock.EXPECT().RejectGroupRequest(mock.Anything, "req-1", reason).Return(nil)
				repoMock.EXPECT().GetContactsByOwner(mock.Anything, "1", entities.OwnerTypeExtensionGroup).Return(emailContact, nil)
				mailMock.EXPECT().SendTemplate(mock.Anything, "grupo@example.com", mock.Anything, mock.Anything).Return(errors.New("smtp error"))
			},
		},
		{
			name: "group without email contact skips the email",
			prepare: func(repoMock *mocks.MockRepository, _ *mocks.MockMailClient) {
				repoMock.EXPECT().GetGroupRequestByID(mock.Anything, "req-1").Return(baseReq, nil)
				repoMock.EXPECT().RejectGroupRequest(mock.Anything, "req-1", reason).Return(nil)
				repoMock.EXPECT().GetContactsByOwner(mock.Anything, "1", entities.OwnerTypeExtensionGroup).
					Return([]entities.Contact{{Type: entities.ContactTypePhone, Value: "0212-5555555"}}, nil)
			},
		},
		{
			name: "contacts lookup error does not fail the rejection",
			prepare: func(repoMock *mocks.MockRepository, _ *mocks.MockMailClient) {
				repoMock.EXPECT().GetGroupRequestByID(mock.Anything, "req-1").Return(baseReq, nil)
				repoMock.EXPECT().RejectGroupRequest(mock.Anything, "req-1", reason).Return(nil)
				repoMock.EXPECT().GetContactsByOwner(mock.Anything, "1", entities.OwnerTypeExtensionGroup).Return(nil, dbErr)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repoMock := mocks.NewMockRepository(t)
			mailMock := mocks.NewMockMailClient(t)
			tt.prepare(repoMock, mailMock)

			s := NewService(repoMock, mailMock, nil, zap.NewNop())
			err := s.RejectGroupRequest(context.Background(), "req-1", reason)
			if tt.wantErr != nil {
				assert.ErrorIs(t, err, tt.wantErr)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

// credentialsFor matches the credentials email data for a group. The password is random, so it is
// only checked to be present.
func credentialsFor(groupName, username string) interface{} {
	return mock.MatchedBy(func(data email.GroupAdminCredentialsData) bool {
		return data.GroupName == groupName &&
			data.Username == username &&
			len(data.Password) == 12
	})
}
