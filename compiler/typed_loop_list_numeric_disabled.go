//go:build !nutria_experimental_numeric_storage

package compiler

func (*loopFastPlan) executeRawList(*[loopMaxRegisters]uint64, int, []uint64, loopType, int64) (int64, bool) {
	panic("numeric storage disabled")
}
func executeRawListSum(*[loopMaxRegisters]uint64, loopFastInstruction, []uint64, int64) (int64, bool) {
	panic("numeric storage disabled")
}
