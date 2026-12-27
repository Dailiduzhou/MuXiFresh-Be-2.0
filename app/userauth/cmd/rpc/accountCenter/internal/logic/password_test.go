package logic

import (
	"context"
	"strings"
	"testing"

	"MuXiFresh-Be-2.0/app/userauth/cmd/rpc/accountCenter/internal/svc"
	"MuXiFresh-Be-2.0/app/userauth/cmd/rpc/accountCenter/pb"
	"MuXiFresh-Be-2.0/app/userauth/model"
	"MuXiFresh-Be-2.0/common/tool"

	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
)

type passwordStore struct {
	model.UserAuthModel
	auth    model.UserAuth
	writes  int
	fail    bool
	matched int64
}

func (m *passwordStore) FindOneByEmail(_ context.Context, email string) (*model.UserAuth, error) {
	if email != m.auth.Email {
		return nil, model.ErrNotFound
	}
	return &m.auth, nil
}

func (m *passwordStore) UpgradePassword(_ context.Context, id primitive.ObjectID, old, hash string) (*mongo.UpdateResult, error) {
	m.writes++
	if m.fail {
		return nil, context.DeadlineExceeded
	}
	if m.auth.ID != id || m.auth.Password != old {
		return &mongo.UpdateResult{}, nil
	}
	m.auth.Password = hash
	return &mongo.UpdateResult{MatchedCount: 1}, nil
}

func (m *passwordStore) UpdateByEmail(_ context.Context, a *model.UserAuth) (*mongo.UpdateResult, error) {
	if m.matched > 0 {
		m.auth.Password = a.Password
	}
	return &mongo.UpdateResult{MatchedCount: m.matched}, nil
}

func TestLoginUpgradeAndReset(t *testing.T) {
	m := &passwordStore{auth: model.UserAuth{ID: primitive.NewObjectID(), UserInfoID: primitive.NewObjectID(), Email: "x@example.com", Password: tool.EncryptedPasswordMD5("pw")}}
	ctx := context.Background()
	s := &svc.ServiceContext{UserAuthClient: m}
	l := NewLoginLogic(ctx, s)
	login := func(email, pw string, ok bool) {
		t.Helper()
		r, err := l.Login(&pb.LoginVerifyReq{Email: email, Password: pw})
		if ok && (err != nil || r.ID != m.auth.UserInfoID.Hex()) || !ok && (err == nil || r != nil) {
			t.Fatal(r, err)
		}
	}
	email := " x@EXAMPLE.COM "
	login(email, "wrong", false)
	login(email, strings.Repeat("x", 73), false)
	login("absent@example.com", "pw", false)
	if m.writes != 0 {
		t.Fatal("unexpected upgrade")
	}
	m.fail = true
	login(email, "pw", true)
	m.fail = false
	login(email, "pw", true)
	if !strings.HasPrefix(m.auth.Password, "$2") {
		t.Fatal("expected bcrypt upgrade")
	}
	login(email, "pw", true)
	login(email, "wrong", false)
	if m.writes != 2 {
		t.Fatal(m.writes)
	}
	reset := NewSetPasswordLogic(ctx, s)
	req := &pb.SetPasswordReq{Email: email, Password: "new"}
	if _, err := reset.SetPassword(req); err != model.ErrNotFound {
		t.Fatal(err)
	}
	m.matched = 1
	if r, err := reset.SetPassword(req); err != nil || !r.Flag || !strings.HasPrefix(m.auth.Password, "$2") || !tool.VerifyPassword("new", m.auth.Password) {
		t.Fatal(r, err)
	}
}

type studentStore struct{ model.UserInfoModel }

func (studentStore) UpdateStudentID(context.Context, primitive.ObjectID, string) (*mongo.UpdateResult, error) {
	return &mongo.UpdateResult{}, nil
}

func TestStudentIDMissing(t *testing.T) {
	l := NewSetStudentIDLogic(context.Background(), &svc.ServiceContext{UserInfoClient: studentStore{}})
	if _, err := l.bindStudentID(&pb.SetStudentIDReq{UserId: primitive.NewObjectID().Hex()}); err != model.ErrNotFound {
		t.Fatal(err)
	}
}
