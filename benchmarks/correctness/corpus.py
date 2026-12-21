"""Pinned, hand-specified contracts, witnesses, and single-site mutations.

The snippets are a small common imperative subset, not an oracle. Expected
results and observable input state are specified independently for each case.
"""
from dataclasses import dataclass
from textwrap import dedent

MAX = (1 << 63) - 1
L = [10, 20, 30]

@dataclass(frozen=True)
class Witness:
    a: int
    b: int
    xs: tuple[int, ...]
    value: int
    after: tuple[int, ...]

@dataclass(frozen=True)
class Mutation:
    name: str
    old: str
    new: str

@dataclass(frozen=True)
class Case:
    name: str
    category: str
    contract: str
    body: str
    witnesses: tuple[Witness, ...]
    mutations: tuple[Mutation, ...]
    mutable: bool = False

    def variant(self, mutation: Mutation | None = None) -> str:
        if mutation is None:
            return self.body
        if mutation.old not in self.body:
            raise ValueError(f"{self.name}/{mutation.name}: edit not found")
        return self.body.replace(mutation.old, mutation.new, 1)

def w(a, b, xs, value, after=None):
    return Witness(a, b, tuple(xs), value, tuple(xs if after is None else after))

def m(name, old, new):
    return Mutation(name, old, new)

CASES = []

def add(name, category, contract, body, witnesses, mutations, mutable=False):
    CASES.append(Case(name, category, contract, dedent(body).strip() + "\n",
                      tuple(witnesses), tuple(mutations), mutable))

# 1. Index and collection bounds. Domain deliberately forbids negative
# indexes even in Python, where a negative index is otherwise legal.
add("lookup", "bounds", "Return element a, or -1 if a is not a valid nonnegative index.", """
    if a < 0 or a >= len(xs):
        return -1
    return xs[a]
""", [w(-1,0,L,-1),w(0,0,L,10),w(2,0,L,30),w(3,0,L,-1),w(0,0,[],-1)],
[m("lower_off_by_one","a < 0","a <= 0"),m("upper_off_by_one","a >= len(xs)","a > len(xs)"),
 m("wrong_guard_connective"," or "," and "),m("negative_index_allowed","a < 0","a < -1"),
 m("wrong_invalid_value","return -1","return 0"),m("shifted_index","xs[a]","xs[a+1]")])

add("adjacent_sum", "bounds", "Return sum of adjacent values at a and a+1, or -1.", """
    if a < 0 or a + 1 >= len(xs):
        return -1
    return xs[a] + xs[a+1]
""", [w(-1,0,L,-1),w(0,0,L,30),w(1,0,L,50),w(2,0,L,-1),w(0,0,[7],-1)],
[m("lower_off_by_one","a < 0","a <= 0"),m("upper_off_by_one",">= len(xs)","> len(xs)"),
 m("guard_ignores_neighbor","a + 1 >=","a >="),m("wrong_guard_connective"," or "," and "),
 m("duplicate_first","xs[a+1]","xs[a]"),m("wrong_operator","xs[a] +","xs[a] -")])

add("reverse_lookup", "bounds", "Return element a positions from the end, or -1.", """
    if a < 0 or a >= len(xs):
        return -1
    return xs[len(xs)-1-a]
""", [w(-1,0,L,-1),w(0,0,L,30),w(2,0,L,10),w(3,0,L,-1),w(0,0,[],-1)],
[m("forgot_minus_one","len(xs)-1-a","len(xs)-a"),m("forward_index","len(xs)-1-a","a"),
 m("upper_off_by_one","a >= len(xs)","a > len(xs)"),m("negative_allowed","a < 0","a < -1"),
 m("wrong_guard_connective"," or "," and "),m("wrong_invalid_value","return -1","return 0")])

add("prefix_sum", "bounds", "Sum exactly the first a values; invalid length returns -1.", """
    if a < 0 or a > len(xs):
        return -1
    total = 0
    for i in range(0,a):
        total += xs[i]
    return total
""", [w(-1,0,L,-1),w(0,0,L,0),w(1,0,L,10),w(3,0,L,60),w(4,0,L,-1),w(0,0,[],0)],
[m("reject_full_prefix","a > len(xs)","a >= len(xs)"),m("negative_length_allowed","a < 0","a < -1"),
 m("inclusive_loop","range(0,a)","range(0,a+1)"),m("skip_first","range(0,a)","range(1,a)"),
 m("wrong_initial","total = 0","total = 1"),m("wrong_accumulation","total +=","total -=")])

add("slice_sum", "bounds", "Sum half-open interval [a,b); reject invalid bounds.", """
    if a < 0 or b < a or b > len(xs):
        return -1
    total = 0
    for i in range(a,b):
        total += xs[i]
    return total
""", [w(-1,1,L,-1),w(2,1,L,-1),w(0,4,L,-1),w(0,3,L,60),w(1,3,L,50),w(2,2,L,0)],
[m("reject_empty","b < a","b <= a"),m("reject_full_slice","b > len(xs)","b >= len(xs)"),
 m("inclusive_end","range(a,b)","range(a,b+1)"),m("ignore_start","range(a,b)","range(0,b)"),
 m("negative_start","a < 0","a < -1"),m("wrong_total","total += xs[i]","total -= xs[i]")])

# 2. Fixed nonnegative integer contracts. The intended value domain is
# signed 64-bit in all languages, even Python's arbitrary precision Int.
add("safe_divide", "arithmetic", "Divide nonnegative integers, rejecting nonpositive denominators.", """
    if a < 0 or b <= 0:
        return -1
    return a // b
""", [w(9,2,[],4),w(0,1,[],0),w(9,0,[],-1),w(-1,2,[],-1),w(9,-1,[],-1),w(MAX,1,[],MAX)],
[m("allow_zero","b <= 0","b < 0"),m("allow_negative_numerator","a < 0","a < -1"),
 m("wrong_connective"," or "," and "),m("wrong_operator","a // b","a % b"),
 m("wrong_result_rounding","a // b","(a + 1) // b"),m("reject_zero_numerator","a < 0","a <= 0")])

add("checked_add", "arithmetic", "Return a+b iff it fits nonnegative Int64, otherwise -1.", """
    if a < 0 or b < 0:
        return -1
    if a > 9223372036854775807-b:
        return -1
    return a + b
""", [w(0,0,[],0),w(4,5,[],9),w(MAX,0,[],MAX),w(MAX-1,1,[],MAX),w(MAX,1,[],-1),w(-1,2,[],-1),w(2,-1,[],-1)],
[m("missing_overflow_guard","a > 9223372036854775807-b","a > 9223372036854775807"),
 m("reject_maximum","a > 9223372036854775807-b","a >= 9223372036854775807-b"),
 m("wrong_overflow_formula","9223372036854775807-b","9223372036854775807-a"),
 m("negative_a_allowed","a < 0","a < -1"),m("negative_b_allowed","b < 0","b < -1"),
 m("wrong_operator","a + b","a - b")])

add("checked_multiply", "arithmetic", "Return a*b iff it fits nonnegative Int64, otherwise -1.", """
    if a < 0 or b < 0:
        return -1
    if b == 0:
        return 0
    if a > 9223372036854775807 // b:
        return -1
    return a * b
""", [w(7,0,[],0),w(0,7,[],0),w(3,4,[],12),w(MAX,1,[],MAX),w(MAX,2,[],-1),w(-1,1,[],-1),w(1,-1,[],-1)],
[m("no_zero_guard","b == 0","b < 0"),m("no_overflow_guard","9223372036854775807 // b","9223372036854775807"),
 m("reject_maximum","a > 9223372036854775807 // b","a >= 9223372036854775807 // b"),
 m("wrong_operator","a * b","a + b"),m("allow_negative_a","a < 0","a < -1"),
 m("bad_zero_identity","return 0","return 1")])

add("checked_subtract", "arithmetic", "Return nonnegative difference, or -1 if operands/order invalid.", """
    if a < 0 or b < 0 or b > a:
        return -1
    return a - b
""", [w(5,3,[],2),w(3,3,[],0),w(3,4,[],-1),w(-1,0,[],-1),w(2,-1,[],-1),w(MAX,0,[],MAX)],
[m("reject_equal","b > a","b >= a"),m("allow_underflow","b > a","b > a+1"),
 m("allow_negative_b","b < 0","b < -1"),m("wrong_sign","a - b","b - a"),
 m("wrong_operator","a - b","a + b"),m("wrong_invalid_value","return -1","return 0")])

add("clamp", "arithmetic", "Clamp a to [0,b]; reject negative upper limit.", """
    if b < 0:
        return -1
    if a < 0:
        return 0
    if a > b:
        return b
    return a
""", [w(1,-1,[],-1),w(-3,10,[],0),w(0,10,[],0),w(3,10,[],3),w(10,10,[],10),w(11,10,[],10),w(1,0,[],0)],
[m("allow_invalid_upper","b < 0","b < -1"),m("wrong_lower","return 0","return -1"),
 m("miss_upper_neighbor","a > b","a > b+1"),m("wrong_upper","return b","return b-1"),
 m("wrong_identity","return a","return a+1"),m("reject_zero_limit","b < 0","b <= 0")])

# 3. Domain models and state-machine invariants.
add("job_transition", "domain", "0=queued,1=running,2=done,3=failed; events start/finish/fail/retry; invalid=-1.", """
    if a == 0 and b == 0:
        return 1
    if a == 1 and b == 1:
        return 2
    if a == 1 and b == 2:
        return 3
    if a == 3 and b == 3:
        return 0
    return -1
""", [w(0,0,[],1),w(1,1,[],2),w(1,2,[],3),w(3,3,[],0),w(2,0,[],-1),w(0,1,[],-1),w(9,0,[],-1)],
[m("start_goes_done","return 1","return 2"),m("finish_goes_failed","return 2","return 3"),
 m("fail_goes_done","return 3","return 2"),m("retry_skips_queue","return 0","return 1"),
 m("permit_invalid_transition","a == 0 and b == 0","a == 0 or b == 0"),m("invalid_preserves_state","return -1","return a")])

add("retry", "domain", "Permit one more attempt iff current attempt is nonnegative and strictly below limit.", """
    if a < 0 or b < 0:
        return 0
    if a < b:
        return 1
    return 0
""", [w(-1,3,[],0),w(1,-1,[],0),w(0,3,[],1),w(2,3,[],1),w(3,3,[],0),w(4,3,[],0),w(0,0,[],0)],
[m("extra_retry","a < b","a <= b"),m("premature_stop","a < b","a < b-1"),
 m("negative_attempt","a < 0","a < -1"),m("invalid_granted","return 0","return 1"),
 m("valid_denied","return 1","return 0"),m("inverse_boundary","a < b","a > b")])

add("permission", "domain", "Role 2 may read/write; role 1 may read; everything else denied.", """
    if a == 2 and (b == 0 or b == 1):
        return 1
    if a == 1 and b == 0:
        return 1
    return 0
""", [w(2,0,[],1),w(2,1,[],1),w(2,2,[],0),w(1,0,[],1),w(1,1,[],0),w(0,0,[],0),w(3,1,[],0)],
[m("admin_unrestricted","(b == 0 or b == 1)","b >= 0"),m("reader_can_write","a == 1 and b == 0","a == 1 and b <= 1"),
 m("role_or_action","a == 1 and b == 0","a == 1 or b == 0"),m("admin_read_denied","b == 0 or b == 1","b == 1"),
 m("wrong_admin_role","a == 2","a >= 2"),m("default_allow","return 0","return 1")])

add("calendar_day", "domain", "Validate month/day in a non-leap Gregorian year, returning 1/0.", """
    if a < 1 or a > 12 or b < 1:
        return 0
    limit = 31
    if a == 2:
        limit = 28
    if a == 4 or a == 6 or a == 9 or a == 11:
        limit = 30
    if b <= limit:
        return 1
    return 0
""", [w(0,1,[],0),w(13,1,[],0),w(1,0,[],0),w(1,31,[],1),w(2,28,[],1),w(2,29,[],0),w(4,31,[],0),w(6,30,[],1)],
[m("zero_month","a < 1","a < 0"),m("month_thirteen","a > 12","a > 13"),m("zero_day","b < 1","b < 0"),
 m("leap_day","limit = 28","limit = 29"),m("april_long","a == 4 or ","a == 3 or "),m("reject_last_day","b <= limit","b < limit")])

add("discount", "domain", "Price in [0,10000], discount percentage [0,100]; floor final price.", """
    if a < 0 or a > 10000 or b < 0 or b > 100:
        return -1
    return a * (100-b) // 100
""", [w(100,25,[],75),w(101,25,[],75),w(100,0,[],100),w(100,100,[],0),w(100,101,[],-1),w(100,-1,[],-1),w(-1,0,[],-1),w(10001,10,[],-1),w(10000,50,[],5000)],
[m("reject_full_discount","b > 100","b >= 100"),m("allow_excess_discount","b > 100","b > 101"),
 m("reject_zero_price","a < 0","a <= 0"),m("allow_negative_discount","b < 0","b < -1"),
 m("discount_not_final","100-b","b"),m("round_up","a * (100-b) // 100","(a * (100-b)+99) // 100")])

# 4. Return completeness and progress. Missing-return edits retain valid
# syntax in each renderer; failing return contracts are observed, not assumed.
add("sign", "control", "Return -1, 0, 1 according to sign.", """
    if a < 0:
        return -1
    if a == 0:
        return 0
    return 1
""", [w(-9,0,[],-1),w(0,0,[],0),w(9,0,[],1)],
[m("missing_final_return","return 1","pass"),m("missing_negative_return","return -1","pass"),
 m("missing_zero_return","return 0","pass"),m("wrong_zero","return 0","return 1"),
 m("wrong_boundary","a < 0","a <= 0"),m("wrong_negative","return -1","return 1")])

add("maximum", "control", "Return the larger integer.", """
    if a > b:
        return a
    return b
""", [w(8,3,[],8),w(3,8,[],8),w(5,5,[],5),w(-3,-5,[],-3)],
[m("missing_final_return","return b","pass"),m("missing_first_return","return a","pass"),
 m("minimum","a > b","a < b"),m("wrong_first","return a","return b"),
 m("wrong_final","return b","return a"),m("increment_result","return b","return b+1")])

add("find_first", "control", "Return first matching nonnegative index or -1.", """
    for i in range(0,len(xs)):
        if xs[i] == a:
            return i
    return -1
""", [w(10,0,L,0),w(30,0,L,2),w(8,0,L,-1),w(2,0,[2,3,2],0),w(1,0,[],-1)],
[m("missing_fallback","return -1","pass"),m("skip_first","range(0,len(xs))","range(1,len(xs))"),
 m("inclusive_loop","range(0,len(xs))","range(0,len(xs)+1)"),m("invert_match","xs[i] == a","xs[i] != a"),
 m("one_based","return i","return i+1"),m("wrong_fallback","return -1","return 0")])

add("countdown", "control", "For n in [0,16], count n decrementing steps; reject other n.", """
    if a < 0 or a > 16:
        return -1
    i = a
    count = 0
    while i > 0:
        count += 1
        i -= 1
    return count
""", [w(0,0,[],0),w(1,0,[],1),w(4,0,[],4),w(16,0,[],16),w(-1,0,[],-1),w(17,0,[],-1)],
[m("no_progress","i -= 1","i -= 0"),m("extra_iteration","i > 0","i >= 0"),
 m("skip_iteration","i -= 1","i -= 2"),m("wrong_count","count += 1","count += 2"),
 m("missing_result","return count","pass"),m("reject_upper_bound","a > 16","a >= 16")])

add("binary_class", "control", "Classify valid scores as below, at/above threshold; reject negative scores.", """
    if a < 0 or b < 0:
        return -1
    if a < b:
        return 0
    return 1
""", [w(-1,1,[],-1),w(1,-1,[],-1),w(0,2,[],0),w(2,2,[],1),w(3,2,[],1)],
[m("missing_final","return 1","pass"),m("missing_lower","return 0","pass"),
 m("wrong_equality","a < b","a <= b"),m("invert_test","a < b","a > b"),
 m("wrong_invalid","return -1","return 0"),m("bad_lower_class","return 0","return 1")])

# 5. Mutability. Read-only input is part of the contract. Rust gets an
# immutable slice for read-only programs; the other languages' natural
# list/slice parameter does not by itself enforce immutability.
add("readonly_first", "mutation", "Read first item without modifying input; empty returns -1.", """
    if len(xs) == 0:
        return -1
    return xs[0]
""", [w(9,0,L,10),w(9,0,[5],5),w(0,0,[],-1)],
[m("write_first","return xs[0]","xs[0] = a\nreturn xs[0]"),
 m("write_last","return xs[0]","xs[len(xs)-1] = a\nreturn xs[0]"),
 m("increment_first","return xs[0]","xs[0] += 1\nreturn xs[0]"),
 m("alias_write","return xs[0]","alias = xs\nalias[0] = a\nreturn xs[0]"),
 m("return_wrong_element","xs[0]","xs[len(xs)-1]"),m("missing_empty_guard","len(xs) == 0","len(xs) < 0")])

add("readonly_total", "mutation", "Sum values without modifying input.", """
    total = 0
    for i in range(0,len(xs)):
        total += xs[i]
    return total
""", [w(9,0,L,60),w(1,0,[2,3],5),w(0,0,[],0)],
[m("mutate_after_read","total += xs[i]","total += xs[i]\n    xs[i] += 1"),
 m("mutate_before_read","total += xs[i]","xs[i] += 1\n    total += xs[i]"),
 m("overwrite_input","total += xs[i]","total += xs[i]\n    xs[i] = a"),
 m("skip_first","range(0,len(xs))","range(1,len(xs))"),m("wrong_initial","total = 0","total = 1"),
 m("wrong_operator","total +=","total -=")])

add("readonly_max", "mutation", "Return maximum without modifying input; empty returns -1.", """
    if len(xs) == 0:
        return -1
    best = xs[0]
    for i in range(1,len(xs)):
        if xs[i] > best:
            best = xs[i]
    return best
""", [w(9,0,L,30),w(9,0,[3,1,2],3),w(9,0,[-8,-3,-5],-3),w(0,0,[],-1)],
[m("overwrite_first","return best","xs[0] = best\nreturn best"),
 m("overwrite_last","return best","xs[len(xs)-1] = best\nreturn best"),
 m("alias_mutation","return best","alias = xs\nalias[0] += 1\nreturn best"),
 m("use_minimum","xs[i] > best","xs[i] < best"),m("wrong_initial","best = xs[0]","best = 0"),
 m("skip_last","range(1,len(xs))","range(1,len(xs)-1)")])

add("readonly_count", "mutation", "Count equal values without modifying input.", """
    count = 0
    for i in range(0,len(xs)):
        if xs[i] == a:
            count += 1
    return count
""", [w(2,0,[2,3,2],2),w(8,0,L,0),w(1,0,[],0),w(10,0,L,1)],
[m("overwrite_matched","count += 1","count += 1\n        xs[i] += 1"),
 m("overwrite_every","if xs[i] == a:","xs[i] = a\n    if xs[i] == a:"),
 m("invert_predicate","xs[i] == a","xs[i] != a"),m("skip_first","range(0,len(xs))","range(1,len(xs))"),
 m("double_count","count += 1","count += 2"),m("wrong_initial","count = 0","count = 1")])

add("replace_at", "mutation", "Replace precisely index a with b, return prior value; invalid index returns -1 without mutation.", """
    if a < 0 or a >= len(xs):
        return -1
    prior = xs[a]
    xs[a] = b
    return prior
""", [w(0,5,L,10,[5,20,30]),w(2,5,L,30,[10,20,5]),w(-1,5,L,-1),w(3,5,L,-1),w(0,5,[],-1)],
[m("skip_update","xs[a] = b","pass"),m("update_wrong_slot","xs[a] = b","xs[a+1] = b"),
 m("wrong_new_value","xs[a] = b","xs[a] = a"),m("return_new","return prior","return b"),
 m("allow_negative_index","a < 0","a < -1"),m("allow_length_index","a >= len(xs)","a > len(xs)")], mutable=True)

# 6. Type boundaries and explicit calls; a shared helper accepts exactly
# two Int arguments and returns their sum. Python's type hints remain
# annotations under the standard Python compile-only baseline.
add("return_identity", "contracts", "Return the exact input integer.", """
    return a
""", [w(0,2,[],0),w(7,3,[],7),w(-5,1,[],-5)],
[m("return_boolean","return a","return True"),m("return_string","return a",'return "7"'),
 m("return_null","return a","return None"),m("return_float","return a","return 1.5"),
 m("invalid_operation","return a",'return a + "x"'),m("missing_return","return a","pass")])

add("add_two", "contracts", "Call the two-Int helper and return its sum.", """
    return helper(a,b)
""", [w(2,3,[],5),w(-1,5,[],4),w(0,0,[],0)],
[m("missing_argument","helper(a,b)","helper(a)"),m("extra_argument","helper(a,b)","helper(a,b,1)"),
 m("string_argument","helper(a,b)",'helper(a,"3")'),m("boolean_argument","helper(a,b)","helper(a,True)"),
 m("float_argument","helper(a,b)","helper(a,1.5)"),m("duplicate_argument","helper(a,b)","helper(a,a)")])

add("numeric_literal", "contracts", "Add one to the input integer in the small-int domain.", """
    return a + 1
""", [w(0,0,[],1),w(7,0,[],8),w(-5,0,[],-4)],
[m("bad_literal_operands","a + 1",'1 + "x"'),m("bad_runtime_operands","a + 1",'a + "x"'),
 m("float_operand","a + 1","a + 0.5"),m("boolean_operand","a + 1","a + False"),
 m("wrong_operator","a + 1","a - 1"),m("wrong_constant","a + 1","a + 2")])

add("typed_branch", "contracts", "Return a if a>=0, otherwise return a positive sentinel.", """
    if a < 0:
        return 99
    return a
""", [w(-3,0,[],99),w(0,0,[],0),w(7,0,[],7)],
[m("bool_branch_return","return 99","return True"),m("string_branch_return","return 99",'return "99"'),
 m("bad_condition","a < 0","a"),m("missing_branch_return","return 99","pass"),
 m("float_default","return a","return 1.5"),m("wrong_sentinel","return 99","return 0")])

add("typed_list_element", "contracts", "Return first integer or zero for empty input.", """
    if len(xs) == 0:
        return 0
    return xs[0]
""", [w(0,0,[],0),w(0,0,[1,2],1),w(0,0,[-4],-4)],
[m("string_index","xs[0]",'xs["0"]'),m("float_index","xs[0]","xs[0.5]"),
 m("out_of_range_literal","xs[0]","xs[99]"),m("empty_wrong_type","return 0","return False"),
 m("return_collection","return xs[0]","return xs"),m("wrong_guard","len(xs) == 0","len(xs) < 0")])
