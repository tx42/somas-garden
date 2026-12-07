//go:build agent

// Temporary runner adapter for the FRED matched-plot study.
package main

import (
	"math/rand"
	"os"
	"selforg-garden/pkg/society"
)

type View = society.Observation
type Action = society.Decision
type Rule = society.Rule
type Proposal = society.ProposalInput
type Order = society.Order
type Offer = society.Offer
type RecordQuery = society.RecordQuery
type VoteChoice = society.VoteChoice

func NewRandom(seed int64) *rand.Rand { return rand.New(rand.NewSource(seed)) }

func main() { blightPlotStudyMain(os.Args[1:]) }
