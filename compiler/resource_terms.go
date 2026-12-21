package compiler

import (
	"math"
	"strconv"
)

// resourceTerm is a bounded-size mathematical integer expression, not an
// interpreter value. nil means no proven bound. A parameter or Len(parameter)
// is evaluated at function entry. Never substitute an upper bound for an
// exact quantity: subtraction and absolute value are not monotone.
type resourceOperator uint8

const (
	resourceConstant resourceOperator = iota
	resourceParameter
	resourceLength
	resourceAbs
	resourceAdd
	resourceSub
	resourceMul
	resourceMax
	resourceMin
)

var resourceOperatorNames = [...]string{"const", "parameter", "length", "abs", "+", "-", "*", "max", "min"}

type resourceTerm struct {
	op          resourceOperator
	value       int64
	slot        int
	name        string
	left, right *resourceTerm
	size        int
}

var resourceZero = &resourceTerm{op: resourceConstant, size: 1}
var resourceOne = &resourceTerm{op: resourceConstant, value: 1, size: 1}

//go:noinline
func resourceConst(n int64) *resourceTerm {
	if n == 0 {
		return resourceZero
	}
	if n == 1 {
		return resourceOne
	}
	return &resourceTerm{op: resourceConstant, value: n, size: 1}
}

//go:noinline
func resourceSymbol(op resourceOperator, slot int, name string) *resourceTerm {
	return &resourceTerm{op: op, slot: slot, name: name, size: 1}
}

func (t *resourceTerm) zero() bool { return t != nil && t.op == resourceConstant && t.value == 0 }
func (t *resourceTerm) one() bool  { return t != nil && t.op == resourceConstant && t.value == 1 }

// min is used only to combine independent upper bounds.
func resourceOp(op resourceOperator, a, b *resourceTerm) *resourceTerm {
	if op == resourceMin {
		if a == nil {
			return b
		}
		if b == nil {
			return a
		}
	}
	if op == resourceMul && (a.zero() || b.zero()) {
		return resourceZero
	}
	if a == nil || (b == nil && op != resourceAbs) {
		return nil
	}
	if op == resourceAdd {
		if a.zero() {
			return b
		}
		if b.zero() {
			return a
		}
	}
	if op == resourceSub && b.zero() {
		return a
	}
	if op == resourceMul {
		if a.one() {
			return b
		}
		if b.one() {
			return a
		}
	}
	if op == resourceMax {
		if a == b {
			return a
		}
		if a.zero() && b.nonnegative() {
			return b
		}
		if b.zero() && a.nonnegative() {
			return a
		}
	}
	if a.op == resourceConstant && (op == resourceAbs || b.op == resourceConstant) {
		x := a.value
		if op == resourceAbs {
			if x == math.MinInt64 {
				return nil
			}
			if x < 0 {
				x = -x
			}
			return resourceConst(x)
		}
		y := b.value
		switch op {
		case resourceAdd:
			if n, ok := addInt(x, y); ok {
				return resourceConst(n)
			}
		case resourceSub:
			if y > 0 && x < math.MinInt64+y || y < 0 && x > math.MaxInt64+y {
				return nil
			}
			return resourceConst(x - y)
		case resourceMul:
			if x == math.MinInt64 && y == -1 || y == math.MinInt64 && x == -1 {
				return nil
			}
			n := x * y
			if y != 0 && n/y == x {
				return resourceConst(n)
			}
		case resourceMax:
			if x > y {
				return a
			}
			return b
		case resourceMin:
			if x < y {
				return a
			}
			return b
		}
		return nil // Never wrap large resource constants.
	}
	size := 1 + a.size
	if b != nil {
		size += b.size
	}
	if size > 128 {
		return nil
	}
	return &resourceTerm{op: op, left: a, right: b, size: size}
}

func (t *resourceTerm) nonnegative() bool {
	if t == nil {
		return false
	}
	switch t.op {
	case resourceConstant:
		return t.value >= 0
	case resourceLength, resourceAbs:
		return true
	case resourceMax:
		return t.left.nonnegative() || t.right.nonnegative()
	case resourceAdd, resourceMul, resourceMin:
		return t.left.nonnegative() && t.right.nonnegative()
	}
	return false
}

func (t *resourceTerm) text() string {
	switch t.op {
	case resourceConstant:
		return strconv.FormatInt(t.value, 10)
	case resourceParameter:
		return t.name
	case resourceLength:
		return "Len(" + t.name + ")"
	case resourceAbs:
		return "abs(" + t.left.text() + ")"
	case resourceMin, resourceMax:
		return resourceOperatorNames[t.op] + "(" + t.left.text() + ", " + t.right.text() + ")"
	default:
		return "(" + t.left.text() + " " + resourceOperatorNames[t.op] + " " + t.right.text() + ")"
	}
}

func (t *resourceTerm) substitute(args []resourceValue) *resourceTerm {
	if t == nil {
		return nil
	}
	switch t.op {
	case resourceConstant:
		return t
	case resourceParameter, resourceLength:
		if t.slot < 0 || t.slot >= len(args) {
			return nil
		}
		if t.op == resourceParameter {
			return args[t.slot].integer
		}
		return args[t.slot].exactLen
	default:
		return resourceOp(t.op, t.left.substitute(args), t.right.substitute(args))
	}
}

// CollectionResources counts cumulative logical additions, not Go heap
// bytes, distinct object counts, or peak live storage. nil is unknown.
type CollectionResources struct {
	ListElements *string `json:"list_elements"`
	DictEntries  *string `json:"dict_entries"`
	SetMembers   *string `json:"set_members"`
}

type resourceCosts [3]*resourceTerm

const (
	resourceList = iota
	resourceDict
	resourceSet
)

func noResourceGrowth() resourceCosts { return resourceCosts{resourceZero, resourceZero, resourceZero} }

//go:noinline
func growth(kind int, n *resourceTerm) resourceCosts {
	c := noResourceGrowth()
	c[kind] = n
	return c
}

//go:noinline
func (c resourceCosts) combine(op resourceOperator, d resourceCosts) resourceCosts {
	for i := range c {
		c[i] = resourceOp(op, c[i], d[i])
	}
	return c
}

//go:noinline
func (c resourceCosts) repeat(n *resourceTerm) resourceCosts {
	for i := range c {
		c[i] = resourceOp(resourceMul, c[i], n)
	}
	return c
}

//go:noinline
func (c resourceCosts) substitute(args []resourceValue) resourceCosts {
	for i := range c {
		c[i] = c[i].substitute(args)
	}
	return c
}

func (c resourceCosts) report() *CollectionResources {
	stringBound := func(t *resourceTerm) *string {
		if t == nil {
			return nil
		}
		v := t.text()
		return &v
	}
	return &CollectionResources{stringBound(c[0]), stringBound(c[1]), stringBound(c[2])}
}
