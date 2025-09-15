module neurfind/datanode

go 1.21

require (
	neurfind/common v0.0.0
	neurfind/proto/datanode v0.0.0
	neurfind/proto/common v0.0.0
	google.golang.org/grpc v1.59.0
	google.golang.org/protobuf v1.31.0
	github.com/google/uuid v1.3.1
	github.com/sirupsen/logrus v1.9.3
	github.com/spf13/viper v1.17.0
)

replace (
	neurfind/common => ../common
	neurfind/proto/datanode => ../proto/datanode
	neurfind/proto/common => ../proto/common
) 