#!/usr/bin/env bash 
cd tests 
for main_go_path in $(find . -type f -name main.go); do
    echo "building $main_go_path"
    cd $(dirname -- $main_go_path)
    go build -o main main.go
    cd - >/dev/null
done
echo "done."