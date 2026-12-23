#!/bin/sh

if [ -n "${PROCTOR_INSTANCE:-}" ]; then
	case "$PROCTOR_INSTANCE" in
		'' | *[!0-9]* | 0*)
			printf 'sf-proctor: PROCTOR_INSTANCE must be a whole number from 1, got %s\n' "$PROCTOR_INSTANCE" >&2
			exit 2
			;;
	esac
	if [ "$PROCTOR_INSTANCE" -gt 32 ]; then
		printf 'sf-proctor: PROCTOR_INSTANCE %s is above 32, so its box subnets and ports would leave the ranges this stack uses\n' "$PROCTOR_INSTANCE" >&2
		exit 2
	fi
	expected_name=sf-proctor-$(printf %02d "$PROCTOR_INSTANCE")
	case "${PROCTOR_INSTANCE_NAME:-}" in
		"$expected_name") ;;
		*)
			printf 'sf-proctor: PROCTOR_INSTANCE_NAME is %s, not %s; proctor.yaml sets project: sf-proctor, which names the instances and which the docker scope and the specifications rely on\n' "${PROCTOR_INSTANCE_NAME:-nothing}" "$expected_name" >&2
			exit 2
			;;
	esac
	project=$PROCTOR_INSTANCE_NAME
	offset=$((PROCTOR_INSTANCE - 1))
	state=${PROCTOR_INSTANCE_DIR:-/tmp/$project}
	port=$((17799 + 10 * offset))
	preview_port=$((17800 + 10 * offset))
else
	project=sf-proctor-01
	offset=0
	state=${PROCTOR_SF_STATE:-/tmp/sf-proctor}
	port=${PROCTOR_SF_PORT:-17799}
	preview_port=${PROCTOR_SF_PREVIEW_PORT:-17800}
fi
box_net=10.213.$((15 + offset))
box_subnets=$box_net.240/28,$box_net.224/28
export project state port preview_port box_net box_subnets
