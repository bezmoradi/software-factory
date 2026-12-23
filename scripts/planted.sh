#!/bin/sh
# a full-line comment
echo hello # a comment at the end of a line
echo "a # and a // inside a string pass"
# shellcheck disable=SC2086
echo $1
