module neurfind/proto/datanode

go 1.21

require (
	neurfind/proto/common v0.0.0
	google.golang.org/grpc v1.59.0
	google.golang.org/protobuf v1.31.0
)

replace (
	neurfind/proto/common => ../common
) 