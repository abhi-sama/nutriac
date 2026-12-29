//go:build !nutria_experimental_prepared_program

package compiler

const programEffectExperiment = false

type programEffectState struct{}

func (*effectAnalysis) recordProgramHostEffects(*effectNode, string) bool { return false }
