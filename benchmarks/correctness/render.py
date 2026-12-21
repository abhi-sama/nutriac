"""Render the common fixture language to normal source code, without
injecting checker-specific assertions, extra guards or trusted annotations.
"""
import ast
import json
from corpus import Case, Mutation

LANGUAGES = ("nutria", "python", "go", "rust")
EXTENSIONS = {"nutria": "nutria", "python": "py", "go": "go", "rust": "rs"}

class Renderer:
    def __init__(self, language):
        self.language = language
        self.declared = {"a", "b", "xs"}

    def expr(self, node):
        lang = self.language
        if isinstance(node, ast.Name):
            return node.id
        if isinstance(node, ast.Constant):
            v = node.value
            if v is None:
                return {"nutria":"null", "go":"nil", "rust":"None"}[lang]
            if isinstance(v, bool):
                return str(v).lower()
            if isinstance(v, int):
                return f"int64({v})" if lang == "go" else f"{v}i64" if lang == "rust" else str(v)
            if isinstance(v, float):
                return f"float64({v})" if lang == "go" else f"{v}f64" if lang == "rust" else str(v)
            if isinstance(v, str):
                return json.dumps(v)
        if isinstance(node, ast.BinOp):
            op = {ast.Add:"+", ast.Sub:"-", ast.Mult:"*", ast.FloorDiv:"/", ast.Mod:"%"}[type(node.op)]
            return f"({self.expr(node.left)} {op} {self.expr(node.right)})"
        if isinstance(node, ast.BoolOp):
            op = " && " if isinstance(node.op, ast.And) else " || "
            return "(" + op.join(self.expr(v) for v in node.values) + ")"
        if isinstance(node, ast.Compare):
            assert len(node.ops) == 1 and len(node.comparators) == 1
            op = {ast.Lt:"<",ast.LtE:"<=",ast.Gt:">",ast.GtE:">=",ast.Eq:"==",ast.NotEq:"!="}[type(node.ops[0])]
            return f"({self.expr(node.left)} {op} {self.expr(node.comparators[0])})"
        if isinstance(node, ast.UnaryOp):
            op = {ast.USub:"-",ast.UAdd:"+",ast.Not:"!"}[type(node.op)]
            return f"({op}{self.expr(node.operand)})"
        if isinstance(node, ast.Subscript):
            idx = self.expr(node.slice)
            if lang == "rust":
                idx = f"({idx}) as usize"
            return f"{self.expr(node.value)}[{idx}]"
        if isinstance(node, ast.Call) and isinstance(node.func,ast.Name):
            name = node.func.id
            args = [self.expr(x) for x in node.args]
            if name == "len":
                return {"nutria":f"Len({args[0]})", "go":f"int64(len({args[0]}))", "rust":f"({args[0]}.len() as i64)"}[lang]
            if name == "helper":
                return f"{'Helper' if lang == 'nutria' else 'helper'}({', '.join(args)})"
        raise ValueError(f"unsupported expression: {ast.dump(node)}")

    def block(self, statements, depth):
        # A nested block has its own lexical declarations, but assignment
        # to an existing name remains assignment in all three typed targets.
        old = self.declared.copy()
        lines = []
        for node in statements:
            lines.extend(self.stmt(node, depth))
        self.declared = old
        return lines

    def stmt(self, node, depth):
        lang = self.language
        indent = "    " * depth
        tail = ";" if lang == "rust" else ""
        E = self.expr
        if isinstance(node, ast.Return):
            return [indent + ("ret " if lang == "nutria" else "return ") + E(node.value) + tail]
        if isinstance(node, ast.Pass):
            return [indent + "// intentionally omitted statement"]
        if isinstance(node, ast.Assign):
            assert len(node.targets) == 1
            target = node.targets[0]
            value = E(node.value)
            prefix = ""
            op = "="
            if isinstance(target,ast.Name) and target.id not in self.declared:
                self.declared.add(target.id)
                if lang == "go":
                    op = ":="
                else:
                    prefix = "let mut " if lang == "rust" else "let "
            return [f"{indent}{prefix}{E(target)} {op} {value}{tail}"]
        if isinstance(node, ast.AugAssign):
            op = {ast.Add:"+=",ast.Sub:"-="}[type(node.op)]
            return [f"{indent}{E(node.target)} {op} {E(node.value)}{tail}"]
        if isinstance(node, ast.If):
            lines = [f"{indent}if {E(node.test)} {{", *self.block(node.body,depth+1)]
            if node.orelse:
                lines.extend([indent+"} else {",*self.block(node.orelse,depth+1)])
            return [*lines,indent+"}"]
        if isinstance(node, ast.While):
            word = "while" if lang == "rust" else "for"
            return [f"{indent}{word} {E(node.test)} {{",*self.block(node.body,depth+1),indent+"}"]
        if isinstance(node, ast.For):
            assert isinstance(node.target,ast.Name) and isinstance(node.iter,ast.Call) and node.iter.func.id=="range"
            name = node.target.id
            first, last = map(E,node.iter.args)
            if lang == "nutria":
                header = f"for {name} := {first}..<{last}"
            elif lang == "go":
                header = f"for {name} := {first}; {name} < {last}; {name}++"
            else:
                header = f"for {name} in {first}..{last}"
            old = self.declared.copy()
            self.declared.add(name)
            body = self.block(node.body,depth+1)
            self.declared = old
            return [indent+header+" {",*body,indent+"}"]
        raise ValueError(f"unsupported statement: {ast.dump(node)}")

def render(case: Case, language: str, variant: Mutation | None = None) -> str:
    body = case.variant(variant)
    ast.parse(body)
    if language == "python":
        return """import sys

def helper(a: int, b: int) -> int:
    return a + b

def work(a: int, b: int, xs: list[int]) -> int:
""" + "".join("    "+line+"\n" for line in body.splitlines()) + """
if __name__ == "__main__":
    a, b, *xs = map(int, sys.argv[1:])
    print(work(a, b, xs))
    for item in xs:
        print(item)
"""
    r = Renderer(language)
    lines = "\n".join(r.block(ast.parse(body).body,1))
    if language == "nutria":
        return """pkg main

import (os/cli, strconv, collections/list)

fun Helper(a: Int, b: Int) Int {
    ret a + b
}
fun Work(a: Int, b: Int, xs: List) Int {
""" + lines + """
}
fun Main() {
    let args = cli.Args()
    let a = strconv.ParseInt(args[0])
    let b = strconv.ParseInt(args[1])
    let xs = []
    for i := 2..<Len(args) {
        list.Append(xs, strconv.ParseInt(args[i]))
    }
    Println(Work(a, b, xs))
    for item := xs {
        Println(item)
    }
}
"""
    if language == "go":
        return """package main

import ("fmt"; "os"; "strconv")

func helper(a, b int64) int64 { return a+b }
func main() {
    args:=os.Args[1:]
    a,err:=strconv.ParseInt(args[0],10,64); if err!=nil { panic(err) }
    b,err:=strconv.ParseInt(args[1],10,64); if err!=nil { panic(err) }
    xs:=make([]int64,0,len(args)-2)
    for _,s:=range args[2:] {
        v,err:=strconv.ParseInt(s,10,64); if err!=nil { panic(err) }
        xs=append(xs,v)
    }
    fmt.Println(work(a,b,xs))
    for _,v:=range xs { fmt.Println(v) }
}
func work(a,b int64,xs []int64) int64 {
""" + lines + "\n}\n"
    if language == "rust":
        typ = "&mut [i64]" if case.mutable else "&[i64]"
        call = "&mut xs" if case.mutable else "&xs"
        return """fn helper(a: i64, b: i64) -> i64 { a+b }
fn main() {
    let args: Vec<String> = std::env::args().skip(1).collect();
    let a: i64 = args[0].parse().unwrap();
    let b: i64 = args[1].parse().unwrap();
    let mut xs: Vec<i64> = args[2..].iter().map(|x| x.parse().unwrap()).collect();
    println!("{}", work(a,b,""" + call + """));
    for item in xs { println!("{}", item); }
}
fn work(a: i64,b: i64,xs: """ + typ + """) -> i64 {
""" + lines + "\n}\n"
    raise ValueError(language)
