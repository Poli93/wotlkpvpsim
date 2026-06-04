#!/bin/bash
cd /home/idan/wotlk
export PATH=$PATH:/usr/local/go/bin
go test ./sim/druid/feral/ -run TestLacerateZoom -tags=with_db -v 2>&1
