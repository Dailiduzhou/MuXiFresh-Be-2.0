package logic

import (
	"context"
	"errors"
	"strings"
	"testing"

	"MuXiFresh-Be-2.0/app/userauth/cmd/rpc/accountCenter/internal/config"
	"MuXiFresh-Be-2.0/app/userauth/cmd/rpc/accountCenter/internal/svc"
	"MuXiFresh-Be-2.0/app/userauth/cmd/rpc/accountCenter/pb"
	"MuXiFresh-Be-2.0/app/userauth/model"
	"MuXiFresh-Be-2.0/common/tool"

	"go.mongodb.org/mongo-driver/bson/primitive"
)

type fakeRegisterUserInfoModel struct {
	model.UserInfoModel
	insertFn func(ctx context.Context, data *model.UserInfo) error
	deleteFn func(ctx context.Context, id string) (int64, error)
}

func (f *fakeRegisterUserInfoModel) Insert(ctx context.Context, data *model.UserInfo) error {
	return f.insertFn(ctx, data)
}

func (f *fakeRegisterUserInfoModel) Delete(ctx context.Context, id string) (int64, error) {
	return f.deleteFn(ctx, id)
}

type fakeRegisterUserAuthModel struct {
	model.UserAuthModel
	insertFn func(ctx context.Context, data *model.UserAuth) error
	findFn   func(context.Context, primitive.ObjectID) (*model.UserAuth, error)
	deleteFn func(context.Context, string) (int64, error)
}

func (f *fakeRegisterUserAuthModel) Insert(ctx context.Context, data *model.UserAuth) error {
	return f.insertFn(ctx, data)
}

func (f *fakeRegisterUserAuthModel) FindOneByUserId(ctx context.Context, id primitive.ObjectID) (*model.UserAuth, error) {
	if f.findFn == nil {
		return nil, model.ErrNotFound
	}
	return f.findFn(ctx, id)
}

func (f *fakeRegisterUserAuthModel) Delete(ctx context.Context, id string) (int64, error) {
	return f.deleteFn(ctx, id)
}

func TestRegister_RollsBackUserInfoOnUserAuthFail(t *testing.T) {
	// UserAuth 写入失败时应回滚已插入的 userinfo（补偿删除，ID 一致）
	var insertedID, deletedID string
	userInfoClient := &fakeRegisterUserInfoModel{
		insertFn: func(ctx context.Context, data *model.UserInfo) error {
			data.ID = primitive.NewObjectID()
			insertedID = data.ID.Hex()
			return nil
		},
		deleteFn: func(ctx context.Context, id string) (int64, error) {
			deletedID = id
			return 1, nil
		},
	}
	authErr := errors.New("mongo down")
	userAuthClient := &fakeRegisterUserAuthModel{
		insertFn: func(ctx context.Context, data *model.UserAuth) error {
			return authErr
		},
	}
	svcCtx := &svc.ServiceContext{
		Config: config.Config{
			DefaultUserInfo: struct {
				Avatar   string
				NickName string
			}{Avatar: "a", NickName: "n"},
		},
		UserInfoClient: userInfoClient,
		UserAuthClient: userAuthClient,
	}
	l := NewRegisterLogic(context.Background(), svcCtx)

	_, err := l.Register(&pb.RegisterDataReq{Email: "x@x.com", Password: "p"})
	if err != authErr {
		t.Fatalf("expected UserAuth error propagated, got: %v", err)
	}
	if insertedID == "" {
		t.Fatal("userinfo should have been inserted")
	}
	if deletedID != insertedID {
		t.Fatalf("rollback should delete the inserted userinfo, inserted=%q deleted=%q", insertedID, deletedID)
	}
}

func TestRegister_UserAuthFailDeleteFail(t *testing.T) {
	// 补偿删除也失败时：仍返回原始 UserAuth 错误（删除失败仅记日志，不吞 err）
	var deleteCalled bool
	userInfoClient := &fakeRegisterUserInfoModel{
		insertFn: func(ctx context.Context, data *model.UserInfo) error {
			data.ID = primitive.NewObjectID()
			return nil
		},
		deleteFn: func(ctx context.Context, id string) (int64, error) {
			deleteCalled = true
			return 0, errors.New("delete failed")
		},
	}
	authErr := errors.New("mongo down")
	userAuthClient := &fakeRegisterUserAuthModel{
		insertFn: func(ctx context.Context, data *model.UserAuth) error {
			return authErr
		},
	}
	svcCtx := &svc.ServiceContext{
		Config: config.Config{
			DefaultUserInfo: struct {
				Avatar   string
				NickName string
			}{Avatar: "a", NickName: "n"},
		},
		UserInfoClient: userInfoClient,
		UserAuthClient: userAuthClient,
	}
	l := NewRegisterLogic(context.Background(), svcCtx)

	_, err := l.Register(&pb.RegisterDataReq{Email: "y@y.com", Password: "p"})
	if err != authErr {
		t.Fatalf("original UserAuth error should be propagated even if rollback delete fails, got: %v", err)
	}
	if !deleteCalled {
		t.Fatal("rollback delete should have been attempted")
	}
}

func TestRegister_SuccessNoRollback(t *testing.T) {
	// UserAuth 成功时：不触发 Delete，返回正常 ID
	var deleteCalled bool
	userInfoClient := &fakeRegisterUserInfoModel{
		insertFn: func(ctx context.Context, data *model.UserInfo) error {
			data.ID = primitive.NewObjectID()
			return nil
		},
		deleteFn: func(ctx context.Context, id string) (int64, error) {
			deleteCalled = true
			return 1, nil
		},
	}
	userAuthClient := &fakeRegisterUserAuthModel{
		insertFn: func(ctx context.Context, data *model.UserAuth) error {
			if !strings.HasPrefix(data.Password, "$2") || !tool.VerifyPassword("p", data.Password) {
				t.Fatal("password not hashed")
			}
			return nil
		},
	}
	svcCtx := &svc.ServiceContext{
		Config: config.Config{
			DefaultUserInfo: struct {
				Avatar   string
				NickName string
			}{Avatar: "a", NickName: "n"},
		},
		UserInfoClient: userInfoClient,
		UserAuthClient: userAuthClient,
	}
	l := NewRegisterLogic(context.Background(), svcCtx)

	resp, err := l.Register(&pb.RegisterDataReq{Email: "z@z.com", Password: "p"})
	if err != nil {
		t.Fatalf("successful register should not error, got: %v", err)
	}
	if deleteCalled {
		t.Fatal("rollback delete should NOT be called on success")
	}
	if resp == nil || resp.ID == "" {
		t.Fatal("successful register should return userinfo ID")
	}
}

func assertRollbackContext(t *testing.T, ctx context.Context) {
	t.Helper()
	if _, ok := ctx.Deadline(); !ok || ctx.Err() != nil {
		t.Fatalf("expected live rollback context with deadline: %v", ctx)
	}
}

func TestRegister_CanceledInsertCompensation(t *testing.T) {
	for _, tc := range []struct {
		name                            string
		insertErr, lookupErr, deleteErr error
		want                            string
	}{
		{"明确冲突", duplicateKeyErr(), nil, nil, "info"},
		{"确认不存在", context.DeadlineExceeded, model.ErrNotFound, nil, "lookup info"},
		{"实际已落库", context.DeadlineExceeded, nil, nil, "lookup auth info"},
		{"无法确认", context.DeadlineExceeded, errors.New("offline"), nil, "lookup"},
		{"清理失败", context.DeadlineExceeded, nil, errors.New("offline"), "lookup auth"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			uid, aid := primitive.NewObjectID(), primitive.NewObjectID()
			var calls []string
			ui := &fakeRegisterUserInfoModel{
				insertFn: func(_ context.Context, data *model.UserInfo) error { data.ID = uid; return nil },
				deleteFn: func(ctx context.Context, id string) (int64, error) {
					assertRollbackContext(t, ctx)
					if id != uid.Hex() {
						t.Fatal(id)
					}
					calls = append(calls, "info")
					return 1, nil
				},
			}
			ua := &fakeRegisterUserAuthModel{
				insertFn: func(context.Context, *model.UserAuth) error { cancel(); return tc.insertErr },
				findFn: func(ctx context.Context, id primitive.ObjectID) (*model.UserAuth, error) {
					assertRollbackContext(t, ctx)
					if id != uid {
						t.Fatal(id)
					}
					calls = append(calls, "lookup")
					return &model.UserAuth{ID: aid, UserInfoID: uid}, tc.lookupErr
				},
				deleteFn: func(ctx context.Context, id string) (int64, error) {
					assertRollbackContext(t, ctx)
					if id != aid.Hex() {
						t.Fatal(id)
					}
					calls = append(calls, "auth")
					return 1, tc.deleteErr
				},
			}
			_, err := NewRegisterLogic(ctx, &svc.ServiceContext{UserInfoClient: ui, UserAuthClient: ua}).Register(&pb.RegisterDataReq{Email: "new@qq.com", Password: "pw"})
			if err == nil || strings.Join(calls, " ") != tc.want {
				t.Fatalf("calls=%q, want %q, err=%v", calls, tc.want, err)
			}
		})
	}
}
