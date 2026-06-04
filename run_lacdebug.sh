#!/bin/bash
cd /home/idan/wotlk
export PATH=$PATH:/usr/local/go/bin
go test ./sim/druid/feral/ -run TestLacerateDebug -tags=with_db -v 2>&1
