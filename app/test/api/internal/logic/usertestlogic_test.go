package logic

import (
	"context"
	"testing"

	"MuXiFresh-Be-2.0/app/test/api/internal/svc"
	"MuXiFresh-Be-2.0/app/test/api/internal/types"
	"MuXiFresh-Be-2.0/app/userauth/model"
	"MuXiFresh-Be-2.0/common/ctxData"

	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
)

func TestExamTruncatesOverlongChoice(t *testing.T) {
	choice := make([]types.ChoiceItem, 100)
	for i := range choice {
		choice[i] = types.ChoiceItem{Number: int64(i + 1), Data: "A"}
	}

	_, c := Exam(choice)

	if len(c) != 85 {
		t.Fatalf("expected choice truncated to 85, got %d", len(c))
	}
}

func TestExamKeepsNormalChoice(t *testing.T) {
	choice := make([]types.ChoiceItem, 5)
	for i := range choice {
		choice[i] = types.ChoiceItem{Number: int64(i + 1), Data: "A"}
	}

	_, c := Exam(choice)

	if len(c) != 5 {
		t.Fatalf("expected 5 choices unchanged, got %d", len(c))
	}
}

func TestExamByNumber(t *testing.T) {
	for _, tc := range []struct {
		name  string
		input []types.ChoiceItem
		want  [7]int64
		count int
	}{
		{"七维乱序", []types.ChoiceItem{{Number: 11, Data: "B"}, {Number: 9, Data: "A"}, {Number: 3, Data: "A"}, {Number: 8, Data: "B"}, {Number: 6, Data: "C"}, {Number: 4, Data: "B"}, {Number: 7, Data: "C"}}, [7]int64{2, 1, 1, 2, 2, 1, 2}, 7},
		{"漏题", []types.ChoiceItem{{Number: 31, Data: "C"}, {Number: 10, Data: "C"}}, [7]int64{2, 1}, 2},
		{"首次为准", []types.ChoiceItem{{Number: 3, Data: "B"}, {Number: 3, Data: "A"}, {Number: 11, Data: "C"}, {Number: 11, Data: "B"}}, [7]int64{1}, 2},
		{"越界", []types.ChoiceItem{{Number: -1}, {Number: 0}, {Number: 86}, {Number: 85, Data: "B"}}, [7]int64{}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, c := Exam(tc.input)
			if got != tc.want || len(c) != tc.count {
				t.Fatal(got, c)
			}
			if tc.name == "首次为准" && c[0].Data != "B" {
				t.Fatal(c)
			}
		})
	}
}

type examUsers struct {
	model.UserInfoModel
	matched int64
}

func (m examUsers) UpdateTestByID(context.Context, *model.UserInfo) (*mongo.UpdateResult, error) {
	return &mongo.UpdateResult{MatchedCount: m.matched}, nil
}

func (m examUsers) FindOne(context.Context, string) (*model.UserInfo, error) {
	return &model.UserInfo{Name: "成员"}, nil
}

func TestExamStorageAndNoForm(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxData.CtxKeyJwtUserID, primitive.NewObjectID().Hex())
	s := &svc.ServiceContext{UserInfoClient: examUsers{}}
	l := NewUserTestLogic(ctx, s)
	if _, err := l.UserTest(&types.TestReq{}); err != model.ErrNotFound {
		t.Fatal(err)
	}
	s.UserInfoClient = examUsers{matched: 1}
	if r, err := l.UserTest(&types.TestReq{}); err != nil || !r.Flag {
		t.Fatal(r, err)
	}
	r, err := NewCheckTestResultLogic(ctx, s).CheckTestResult(&types.TestInfoReq{UserID: "myself"})
	if err != nil || r.Name != "成员" || r.Grade+r.Major+r.Gender != "" {
		t.Fatal(r, err)
	}
}
