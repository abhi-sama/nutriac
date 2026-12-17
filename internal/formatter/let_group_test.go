package formatter

import "testing"

func TestFormatPreservesExplicitLetGroupsAndStandaloneBindings(t *testing.T) {
	check(t, `pkg main
fun Main(){
let   (
   a=1 // first

   // keep this comment
   b=a+2
   c=(
1+2
)
)
let d=0
let e=d+1
let (f, _ )=(b,c)
Println(e,f)
}
`, `pkg main
fun Main() {
    let (
        a = 1 // first

        // keep this comment
        b = a + 2
        c = (
            1 + 2
        )
    )
    let d = 0
    let e = d + 1
    let (f, _) = (b, c)
    Println(e, f)
}
`)
}
