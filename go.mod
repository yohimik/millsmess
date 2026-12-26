module github.com/staringfun/millsmess

go 1.27.5

require (
	cloud.google.com/go/pubsub/v2 v2.10.0
	github.com/alicebob/miniredis/v2 v2.35.0
	github.com/coder/websocket v1.8.17
	github.com/pion/rtcp v1.2.21
	github.com/pion/webrtc/v4 v4.2.31
	github.com/staringfun/millsmess/pkg/adapters/dgrrws v1.0.0-rc.0
	github.com/staringfun/millsmess/pkg/adapters/gcpubsub v1.0.0-rc.0
	github.com/staringfun/millsmess/pkg/adapters/guestapi v1.0.0-rc.0
	github.com/staringfun/millsmess/pkg/adapters/kafka v1.0.0-rc.0
	github.com/staringfun/millsmess/pkg/adapters/native v1.0.0-rc.0
	github.com/staringfun/millsmess/pkg/adapters/pion v1.0.0-rc.0
	github.com/staringfun/millsmess/pkg/adapters/placement v1.0.0-rc.0
	github.com/staringfun/millsmess/pkg/adapters/redisstore v1.0.0-rc.0
	github.com/staringfun/millsmess/pkg/adapters/tcpserver v1.0.0-rc.0
	github.com/staringfun/millsmess/pkg/adapters/ws v1.0.0-rc.0
	github.com/staringfun/millsmess/pkg/bus v1.0.0-rc.0
	github.com/staringfun/millsmess/pkg/contracts v1.0.0-rc.0
	github.com/staringfun/millsmess/pkg/ports v1.0.0-rc.0
	github.com/staringfun/millsmess/pkg/session v1.0.0-rc.0
	github.com/staringfun/millsmess/pkg/sessionengine v1.0.0-rc.0
	github.com/twmb/franz-go/pkg/kfake v0.0.0-20261223045904-d440928ec96b
	golang.org/x/time v0.16.0
)

require (
	cloud.google.com/go v0.123.0 // indirect
	cloud.google.com/go/auth v0.24.7 // indirect
	cloud.google.com/go/auth/oauth2adapt v0.3.1 // indirect
	cloud.google.com/go/compute/metadata v0.10.0 // indirect
	cloud.google.com/go/iam v1.15.1 // indirect
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/dgrr/websocket v0.1.1 // indirect
	github.com/dgryski/go-rendezvous v0.0.0-20200823014737-9f7001d12a5f // indirect
	github.com/felixge/httpsnoop v1.1.0 // indirect
	github.com/go-logr/logr v1.4.4 // indirect
	github.com/go-logr/stdr v1.2.2 // indirect
	github.com/gobwas/httphead v0.1.0 // indirect
	github.com/gobwas/ws v1.6.1 // indirect
	github.com/google/go-cmp v0.7.0 // indirect
	github.com/google/s2a-go v0.1.11 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/googleapis/enterprise-certificate-proxy v0.3.26 // indirect
	github.com/googleapis/gax-go/v2 v2.27.1 // indirect
	github.com/graphql-go/graphql v0.8.1 // indirect
	github.com/klauspost/compress v1.21.0 // indirect
	github.com/mattn/go-colorable v0.1.14 // indirect
	github.com/mattn/go-isatty v0.0.20 // indirect
	github.com/maurice2k/tcpserver v1.2.0 // indirect
	github.com/maurice2k/ultrapool v1.1.1 // indirect
	github.com/molecule-man/go-brrr v1.3.2-0.20261101111244-7f3bd1ff320b // indirect
	github.com/panjf2000/ants/v2 v2.12.1 // indirect
	github.com/panjf2000/gnet/v2 v2.10.1 // indirect
	github.com/pelletier/go-toml/v2 v2.2.4 // indirect
	github.com/pierrec/lz4/v4 v4.1.34 // indirect
	github.com/pion/datachannel v1.6.4 // indirect
	github.com/pion/dtls/v3 v3.1.16 // indirect
	github.com/pion/ice/v4 v4.4.11 // indirect
	github.com/pion/interceptor v0.1.53 // indirect
	github.com/pion/logging v0.2.4 // indirect
	github.com/pion/mdns/v2 v2.2.2 // indirect
	github.com/pion/randutil v0.1.0 // indirect
	github.com/pion/rtp v1.10.6 // indirect
	github.com/pion/sctp v1.12.3 // indirect
	github.com/pion/sdp/v3 v3.0.20 // indirect
	github.com/pion/srtp/v3 v3.1.3 // indirect
	github.com/pion/stun/v4 v4.0.1 // indirect
	github.com/pion/transport/v5 v5.1.7 // indirect
	github.com/pion/turn/v5 v5.1.5 // indirect
	github.com/redis/go-redis/v9 v9.17.3 // indirect
	github.com/rs/zerolog v1.35.1 // indirect
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3 // indirect
	github.com/twmb/franz-go v1.22.5 // indirect
	github.com/twmb/franz-go/pkg/kmsg v1.15.3 // indirect
	github.com/valyala/bytebufferpool v1.0.0 // indirect
	github.com/valyala/fasthttp v1.84.0 // indirect
	github.com/wlynxg/anet v0.0.5 // indirect
	github.com/yohimik/kit/pkg/clock v1.0.0-rc.2 // indirect
	github.com/yohimik/kit/pkg/config v1.0.0-rc.2 // indirect
	github.com/yohimik/kit/pkg/flags v1.0.0-rc.1 // indirect
	github.com/yohimik/kit/pkg/graceful v1.0.0-rc.2 // indirect
	github.com/yohimik/kit/pkg/logger v1.0.0-rc.2 // indirect
	github.com/yohimik/kit/pkg/pubsub v1.0.0-rc.1 // indirect
	github.com/yohimik/kit/pkg/service v1.0.0-rc.3 // indirect
	github.com/yuin/gopher-lua v1.1.1 // indirect
	go.opencensus.io v0.24.0 // indirect
	go.opentelemetry.io/auto/sdk v1.2.2 // indirect
	go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc v0.72.0 // indirect
	go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp v0.72.0 // indirect
	go.opentelemetry.io/otel v1.48.0 // indirect
	go.opentelemetry.io/otel/log v1.48.0 // indirect
	go.opentelemetry.io/otel/metric v1.48.0 // indirect
	go.opentelemetry.io/otel/sdk v1.48.0 // indirect
	go.opentelemetry.io/otel/trace v1.48.0 // indirect
	go.uber.org/multierr v1.11.0 // indirect
	go.uber.org/zap v1.28.0 // indirect
	golang.org/x/crypto v0.61.0 // indirect
	golang.org/x/net v0.65.0 // indirect
	golang.org/x/oauth2 v0.38.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/text v0.45.0 // indirect
	google.golang.org/api v0.319.0 // indirect
	google.golang.org/genproto v0.0.0-20261123191846-1e707ab9fbc2 // indirect
	google.golang.org/genproto/googleapis/api v0.0.0-20261208174415-ec42e8b014cb // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20261208174415-ec42e8b014cb // indirect
	google.golang.org/grpc v1.86.0 // indirect
	google.golang.org/protobuf v1.36.12 // indirect
	gopkg.in/natefinch/lumberjack.v2 v2.2.1 // indirect
	gopkg.in/yaml.v3 v3.0.1 // indirect
)

replace (
	github.com/staringfun/millsmess/pkg/adapters/dgrrws => ./pkg/adapters/dgrrws
	github.com/staringfun/millsmess/pkg/adapters/gcpubsub => ./pkg/adapters/gcpubsub
	github.com/staringfun/millsmess/pkg/adapters/guestapi => ./pkg/adapters/guestapi
	github.com/staringfun/millsmess/pkg/adapters/kafka => ./pkg/adapters/kafka
	github.com/staringfun/millsmess/pkg/adapters/native => ./pkg/adapters/native
	github.com/staringfun/millsmess/pkg/adapters/pion => ./pkg/adapters/pion
	github.com/staringfun/millsmess/pkg/adapters/placement => ./pkg/adapters/placement
	github.com/staringfun/millsmess/pkg/adapters/redisstore => ./pkg/adapters/redisstore
	github.com/staringfun/millsmess/pkg/adapters/tcpserver => ./pkg/adapters/tcpserver
	github.com/staringfun/millsmess/pkg/adapters/ws => ./pkg/adapters/ws
	github.com/staringfun/millsmess/pkg/bus => ./pkg/bus
	github.com/staringfun/millsmess/pkg/contracts => ./pkg/contracts
	github.com/staringfun/millsmess/pkg/ports => ./pkg/ports
	github.com/staringfun/millsmess/pkg/session => ./pkg/session
)

replace github.com/staringfun/millsmess/pkg/sessionengine => ./pkg/sessionengine
