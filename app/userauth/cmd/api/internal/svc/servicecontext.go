package svc

import (
	"MuXiFresh-Be-2.0/app/userauth/cmd/api/internal/common/mailer"
	"MuXiFresh-Be-2.0/app/userauth/cmd/api/internal/config"
	"MuXiFresh-Be-2.0/app/userauth/cmd/rpc/accountCenter/accountcenterclient"
	"MuXiFresh-Be-2.0/app/userauth/cmd/rpc/accountCenter/pb"
	"MuXiFresh-Be-2.0/common/rpcauth"

	"github.com/zeromicro/go-zero/core/stores/redis"
	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc"
)

type ServiceContext struct {
	Config              config.Config
	Mailer              *mailer.Mailer
	RedisClient         *redis.Redis
	AccountCenterClient accountcenterclient.AccountCenterClient
}

func NewServiceContext(c config.Config) *ServiceContext {
	// 账户 RPC 包含密码等敏感信息，失败和慢调用日志也不得记录报文。
	for _, method := range pb.AccountCenterClient_ServiceDesc.Methods {
		zrpc.DontLogClientContentForMethod("/" + pb.AccountCenterClient_ServiceDesc.ServiceName + "/" + method.MethodName)
	}

	clientInterceptor, err := rpcauth.UnaryClientInterceptor(c.Infra.RpcAuth.Token)
	if err != nil {
		panic(err)
	}
	rpcOpts := []zrpc.ClientOption{
		zrpc.WithDialOption(grpc.WithChainUnaryInterceptor(clientInterceptor)),
	}

	return &ServiceContext{
		Config:              c,
		Mailer:              mailer.New(),
		RedisClient:         redis.MustNewRedis(c.Infra.Redis),
		AccountCenterClient: accountcenterclient.NewAccountCenterClient(zrpc.MustNewClient(c.AccountCenterConf, rpcOpts...)),
	}
}
