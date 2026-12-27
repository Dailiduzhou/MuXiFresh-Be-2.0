package logic

import (
	"context"

	formmodel "MuXiFresh-Be-2.0/app/form/model"
	"MuXiFresh-Be-2.0/app/task/cmd/rpc/submission/internal/svc"
	"MuXiFresh-Be-2.0/app/task/cmd/rpc/submission/pb"

	"github.com/zeromicro/go-zero/core/logx"
)

type GetAllSubmissionStatusLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewGetAllSubmissionStatusLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GetAllSubmissionStatusLogic {
	return &GetAllSubmissionStatusLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

func (l *GetAllSubmissionStatusLogic) GetAllSubmissionStatus(in *pb.GetAllSubmissionStatusReq) (*pb.GetAllSubmissionStatusResp, error) {

	submissions, err := l.svcCtx.SubmissionModel.FindByAssignmentID(l.ctx, in.AssignmentID)
	if err != nil {
		return nil, err
	}
	var completions []*pb.Completion
	for _, submission := range submissions {
		userId := submission.UserId.Hex()
		userInfo, err := l.svcCtx.UserInfoModel.FindOne(l.ctx, userId)
		if err != nil {
			return nil, err
		}

		entryForm, err := formmodel.OptionalEntryForm(l.ctx, l.svcCtx.EntryFormModel, userInfo.EntryFormID)
		if err != nil {
			return nil, err
		}
		avatar := entryForm.Avatar
		if avatar == "" {
			avatar = userInfo.Avatar
		}
		completions = append(completions, &pb.Completion{
			UserId:  userId,
			Name:    userInfo.Name,
			Avatar:  avatar,
			Email:   userInfo.Email,
			Grade:   entryForm.Grade,
			School:  userInfo.School,
			Status:  submission.Status,
			Version: submission.VersionNum,
		})
	}
	return &pb.GetAllSubmissionStatusResp{
		Completions: completions,
	}, nil
}
