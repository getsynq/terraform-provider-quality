#!/bin/sh
# Fails if the commit of buf.build/getsynq/api in buf.gen.yaml and the commit of
# the Go SDK versions in go.mod differ. A Go SDK version holds the first 12
# characters of the commit, for example v1.36.12-20261208144229-21a2c6bde0bb.2.
#
# Runs on macOS and Linux. Run it from any directory of the repository.
set -eu

root=$(cd "$(dirname "$0")/.." && pwd)

gen_commit=$(sed -n 's|.*buf\.build/getsynq/api:\([0-9a-f]*\).*|\1|p' "$root/buf.gen.yaml" | head -n 1)
if [ -z "$gen_commit" ]; then
	echo "check-api-pin: buf.gen.yaml has no input buf.build/getsynq/api:<commit>" >&2
	exit 1
fi
if [ "${#gen_commit}" -lt 12 ]; then
	echo "check-api-pin: the commit $gen_commit in buf.gen.yaml is shorter than 12 characters" >&2
	exit 1
fi
want=$(printf '%s' "$gen_commit" | cut -c1-12)

status=0
found=0
for module in buf.build/gen/go/getsynq/api/protocolbuffers/go buf.build/gen/go/getsynq/api/grpc/go; do
	version=$(awk -v m="$module" '$1 == m { print $2; exit } $1 == "require" && $2 == m { print $3; exit }' "$root/go.mod")
	if [ -z "$version" ]; then
		continue
	fi
	found=1
	# v<semver>-<timestamp>-<commit>.<plugin revision>
	got=$(printf '%s' "$version" | sed -n 's|^v[^-]*-[0-9]*-\([0-9a-f]\{12\}\)\..*$|\1|p')
	if [ "$got" != "$want" ]; then
		echo "check-api-pin: $module $version has the commit '$got', buf.gen.yaml has $gen_commit" >&2
		status=1
	fi
done
if [ "$found" -eq 0 ]; then
	echo "check-api-pin: go.mod does not require the Go SDK buf.build/gen/go/getsynq/api" >&2
	exit 1
fi
if [ "$status" -eq 0 ]; then
	echo "check-api-pin: buf.gen.yaml and go.mod pin the commit $want"
fi
exit "$status"
