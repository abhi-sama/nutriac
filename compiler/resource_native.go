package compiler

import "strings"

// Explicit native classifications. A new export is unknown (not zero)
// until its language-level collection semantics are audited.
func resourceNativeClass(name string) string {
	if parallelExperimentEnabled && isParallelTransform(name) {
		return "unknown"
	}
	key := "|" + name + "|"
	for _, g := range resourceNativeGroups {
		if strings.Contains(g.names, key) {
			return g.class
		}
	}
	return ""
}

var resourceNativeGroups = []struct{ class, names string }{
	{"zero", "|core.Print|core.Println|core.Len|list.Pop|list.TryPop|dict.Get|set.New|set.Contains|"},
	{"zero", "|text.Load|text.TryLoad|text.TryCreate|text.ReadLine|text.Lines|text.TryLines|text.StdinLines|text.Repeat|text.TrimSpace|text.Join|text.Format|text.HasPrefix|text.HasAnySuffix|text.IsBlank|text.HasSuffix|text.Contains|text.NewReplacer|text.TryNewReplacer|text.Replace|text.Lower|"},
	{"zero", "|json.Dumps|json.TryStdinItems|env.Lookup|datetime.Now|datetime.Parse|datetime.TryParse|datetime.Format|datetime.FormatUTC|datetime.Compare|datetime.Between|datetime.DurationParts|random.New|random.SystemSeed|random.IntN|"},
	{"zero", "|cli.Fail|result.Ok|result.Value|result.Code|result.Error|test.Equal|test.ExpectError|glob.Compile|glob.TryCompile|glob.Match|regex.Compile|regex.TryCompile|regex.Match|"},
	{"zero", "|strconv.FormatInt|strconv.ParseInt|strconv.TryParseInt|strconv.ParseFloat|strconv.TryParseFloat|math.Abs|math.TryAbs|math.Sqrt|math.Min|math.Max|math.ToFloat|math.ToInt|math.FloorToInt|math.CeilToInt|math.TruncToInt|math.TryFloorToInt|math.TryCeilToInt|math.TryTruncToInt|"},
	{"bounded", "|list.Append|list.Reverse|list.Slice|set.Add|set.FromList|text.Split|text.Words|text.WordCounts|cli.Args|json.Loads|json.Load|json.TryLoad|http.TryGetJSON|regex.FindFirst|"},
	{"unknown", "|list.Sorted|"},
}

func (s *resourceScan) nativeCall(name string, args []resourceValue) (resourceValue, resourceCosts) {
	v := resourceValue{}
	c := noResourceGrowth()
	arg := func(i int) resourceValue {
		if i >= len(args) {
			return resourceValue{}
		}
		return args[i]
	}
	switch name {
	case "core.Len":
		v.kind = "Int"
		// Len does not accept a range at runtime.
		if arg(0).kind != "range" {
			v.integer = arg(0).exactLen
		}
	case "list.Append":
		c = growth(resourceList, resourceOne)
	case "set.Add":
		c = growth(resourceSet, resourceOne)
	case "set.New":
		v.kind = "Set"
		v.exactLen = resourceZero
		v.upperLen = resourceZero
	case "list.Reverse":
		v.kind = "List"
		v.upperLen = arg(0).upperLen
		v.exactLen = arg(0).exactLen
		c = growth(resourceList, v.upperLen)
	case "list.Slice":
		v.kind = "List"
		v.upperLen = arg(0).upperLen
		delta := resourceOp("-", arg(2).integer, arg(1).integer)
		if delta != nil {
			v.exactLen = resourceOp("max", resourceZero, delta)
			v.upperLen = v.exactLen
		}
		c = growth(resourceList, v.upperLen)
	case "set.FromList":
		v.kind = "Set"
		v.upperLen = arg(0).upperLen
		c = growth(resourceSet, v.upperLen)
	case "text.Split", "text.Words":
		v.kind = "List"
		v.upperLen = resourceConst(sourceLimit)
		if name == "text.Split" {
			v.upperLen = resourceConst(splitFieldLimit)
		}
		if length := arg(0).exactLen; length != nil && arg(0).kind == "String" {
			if name == "text.Split" {
				length = resourceOp("+", length, resourceOne)
			}
			v.upperLen = resourceOp("min", v.upperLen, length)
		}
		c = growth(resourceList, v.upperLen)
	case "text.WordCounts":
		v.kind = "Dict"
		v.upperLen = resourceConst(textWordKeyLimit)
		c = growth(resourceDict, v.upperLen)
	case "cli.Args":
		v.kind = "List"
		v.upperLen = resourceConst(maxScriptArgs)
		c = growth(resourceList, v.upperLen)
	case "json.Loads", "json.Load", "json.TryLoad", "http.TryGetJSON":
		// Every materialized JSON element or entry consumes at least
		// one input byte; decodeJSON enforces sourceLimit before parsing.
		bound := resourceConst(sourceLimit)
		if name == "json.Loads" && arg(0).kind == "String" && arg(0).exactLen != nil {
			bound = resourceOp("min", bound, arg(0).exactLen)
		}
		c = resourceCosts{bound, bound, resourceZero}
	case "regex.FindFirst":
		v.kind = "Dict"
		v.exactLen = resourceConst(3)
		v.upperLen = v.exactLen
		// One result dictionary plus one three-field dictionary per capture.
		c = resourceCosts{resourceConst(regexGroupLimit), resourceConst(3 * (regexGroupLimit + 1)), resourceZero}
	case "list.Sorted":
		v.kind = "List"
		v.upperLen = arg(0).upperLen
		v.exactLen = arg(0).exactLen
		// Comparator call count is not modeled. Only a proven zero
		// callback cost per category survives repetition.
		callback := s.a.analyze(arg(1).target, s.depth+1).repeat(nil)
		c = growth(resourceList, v.upperLen).combine("+", callback)
	case "text.Lines", "text.TryLines", "text.StdinLines":
		v.kind = "textstream"
		v.upperLen = resourceConst(textStreamLimit + 1)
		v.stableLen = true // traversal byte limit, not a current length
	case "json.TryStdinItems":
		v.kind = "jsonstream"
		v.upperLen = resourceConst(jsonStreamByteLimit + 1)
		v.stableLen = true
	default:
		if resourceNativeClass(name) != "zero" {
			c = resourceCosts{}
		}
	}
	return v, c
}
