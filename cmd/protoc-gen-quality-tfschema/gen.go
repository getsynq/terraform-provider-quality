package main

// Rebuilds the image and the Go code of the test proto. To update the golden
// files, run `go test ./cmd/protoc-gen-quality-tfschema -update`.
//go:generate sh -c "cd testdata && go tool buf build -o image.binpb && go tool buf generate"
