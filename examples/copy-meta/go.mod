module blip_plugin

go 1.26.0

toolchain go1.27.5

replace github.com/block/blip/v2 => ../../

require github.com/block/blip/v2 v2.0.0-00010101000000-000000000000

require (
	github.com/aws/aws-sdk-go-v2 v1.51.4 // indirect
	github.com/aws/smithy-go v1.33.1 // indirect
	go.yaml.in/yaml/v2 v2.4.5 // indirect
)
