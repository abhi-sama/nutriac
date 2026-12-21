package compiler

import "strings"

type resourceNative uint8

const (
	nativeUnclassified resourceNative = iota
	nativeUnknown
	nativeZero
	nativeLen
	nativeAppend
	nativeSetAdd
	nativeSetNew
	nativeReverse
	nativeSlice
	nativeSetFromList
	nativeSplit
	nativeWords
	nativeWordCounts
	nativeArgs
	nativeJSONLoads
	nativeJSONRead
	nativeRegexFind
	nativeSorted
	nativeTextStream
	nativeJSONStream
)

// Every native export is classified explicitly. Unknown or new names
// remain conservative; the table is also used for the dispatch itself.
var resourceNativeGroups = []struct {
	kind  resourceNative
	names string
}{
	{nativeZero, "|core.Print|core.Println|list.Pop|list.TryPop|dict.Get|set.Contains|text.Load|text.TryLoad|text.TryCreate|text.ReadLine|text.Repeat|text.TrimSpace|text.Join|text.Format|text.HasPrefix|text.HasAnySuffix|text.IsBlank|text.HasSuffix|text.Contains|text.NewReplacer|text.TryNewReplacer|text.Replace|text.Lower|json.Dumps|env.Lookup|datetime.Now|datetime.Parse|datetime.TryParse|datetime.Format|datetime.FormatUTC|datetime.Compare|datetime.Between|datetime.DurationParts|random.New|random.SystemSeed|random.IntN|cli.Fail|result.Ok|result.Value|result.Code|result.Error|test.Equal|test.ExpectError|glob.Compile|glob.TryCompile|glob.Match|regex.Compile|regex.TryCompile|regex.Match|strconv.FormatInt|strconv.ParseInt|strconv.TryParseInt|strconv.ParseFloat|strconv.TryParseFloat|math.Abs|math.TryAbs|math.Sqrt|math.Min|math.Max|math.ToFloat|math.ToInt|math.FloorToInt|math.CeilToInt|math.TruncToInt|math.TryFloorToInt|math.TryCeilToInt|math.TryTruncToInt|"},
	{nativeLen, "|core.Len|"},
	{nativeAppend, "|list.Append|"},
	{nativeSetAdd, "|set.Add|"},
	{nativeSetNew, "|set.New|"},
	{nativeReverse, "|list.Reverse|"},
	{nativeSlice, "|list.Slice|"},
	{nativeSetFromList, "|set.FromList|"},
	{nativeSplit, "|text.Split|"},
	{nativeWords, "|text.Words|"},
	{nativeWordCounts, "|text.WordCounts|"},
	{nativeArgs, "|cli.Args|"},
	{nativeJSONLoads, "|json.Loads|"},
	{nativeJSONRead, "|json.Load|json.TryLoad|http.TryGetJSON|"},
	{nativeRegexFind, "|regex.FindFirst|"},
	{nativeSorted, "|list.Sorted|"},
	{nativeTextStream, "|text.Lines|text.TryLines|text.StdinLines|"},
	{nativeJSONStream, "|json.TryStdinItems|"},
}

func resourceNativeID(name string) resourceNative {
	if parallelExperimentEnabled && isParallelTransform(name) {
		return nativeUnknown
	}
	key := "|" + name + "|"
	for _, group := range resourceNativeGroups {
		if strings.Contains(group.names, key) {
			return group.kind
		}
	}
	return nativeUnclassified
}

func resourceNativeForCall(name string) resourceNative {
	op := resourceNativeID(name)
	if op == nativeUnclassified {
		return nativeUnknown
	}
	return op
}

// Used by the exhaustive native classification test.
func resourceNativeClass(name string) string {
	switch resourceNativeID(name) {
	case nativeUnclassified:
		return ""
	case nativeUnknown, nativeSorted:
		return "unknown"
	case nativeZero, nativeLen, nativeSetNew, nativeTextStream, nativeJSONStream:
		return "zero"
	default:
		return "bounded"
	}
}

func (s *resourceScan) nativeCall(op resourceNative, args []resourceValue) (resourceValue, resourceCosts) {
	v := resourceValue{}
	c := noResourceGrowth()
	arg := func(i int) resourceValue {
		if i >= len(args) {
			return resourceValue{}
		}
		return args[i]
	}
	switch op {
	case nativeLen:
		v.kind = resourceIntKind
		// Len does not accept a range at runtime.
		if arg(0).kind != resourceRangeKind {
			v.integer = arg(0).exactLen
		}
	case nativeAppend:
		c = growth(resourceList, resourceOne)
	case nativeSetAdd:
		c = growth(resourceSet, resourceOne)
	case nativeSetNew:
		v.kind = resourceSetKind
		v.exactLen = resourceZero
		v.upperLen = resourceZero
	case nativeReverse:
		v.kind = resourceListKind
		v.upperLen = arg(0).upperLen
		v.exactLen = arg(0).exactLen
		c = growth(resourceList, v.upperLen)
	case nativeSlice:
		v.kind = resourceListKind
		v.upperLen = arg(0).upperLen
		delta := resourceOp(resourceSub, arg(2).integer, arg(1).integer)
		if delta != nil {
			v.exactLen = resourceOp(resourceMax, resourceZero, delta)
			v.upperLen = v.exactLen
		}
		c = growth(resourceList, v.upperLen)
	case nativeSetFromList:
		v.kind = resourceSetKind
		v.upperLen = arg(0).upperLen
		c = growth(resourceSet, v.upperLen)
	case nativeSplit, nativeWords:
		v.kind = resourceListKind
		v.upperLen = resourceConst(sourceLimit)
		if op == nativeSplit {
			v.upperLen = resourceConst(splitFieldLimit)
		}
		if length := arg(0).exactLen; length != nil && arg(0).kind == resourceStringKind {
			if op == nativeSplit {
				length = resourceOp(resourceAdd, length, resourceOne)
			}
			v.upperLen = resourceOp(resourceMin, v.upperLen, length)
		}
		c = growth(resourceList, v.upperLen)
	case nativeWordCounts:
		v.kind = resourceDictKind
		v.upperLen = resourceConst(textWordKeyLimit)
		c = growth(resourceDict, v.upperLen)
	case nativeArgs:
		v.kind = resourceListKind
		v.upperLen = resourceConst(maxScriptArgs)
		c = growth(resourceList, v.upperLen)
	case nativeJSONLoads, nativeJSONRead:
		// Every materialized JSON element or entry consumes at least
		// one input byte; decodeJSON enforces sourceLimit before parsing.
		bound := resourceConst(sourceLimit)
		if op == nativeJSONLoads && arg(0).kind == resourceStringKind && arg(0).exactLen != nil {
			bound = resourceOp(resourceMin, bound, arg(0).exactLen)
		}
		c = resourceCosts{bound, bound, resourceZero}
	case nativeRegexFind:
		v.kind = resourceDictKind
		v.exactLen = resourceConst(3)
		v.upperLen = v.exactLen
		// One result dictionary plus one three-field dictionary per capture.
		c = resourceCosts{resourceConst(regexGroupLimit), resourceConst(3 * (regexGroupLimit + 1)), resourceZero}
	case nativeSorted:
		v.kind = resourceListKind
		v.upperLen = arg(0).upperLen
		v.exactLen = arg(0).exactLen
		// Comparator call count is not modeled. Only a proven zero
		// callback cost per category survives repetition.
		callback := s.a.analyze(arg(1).target, s.depth+1).repeat(nil)
		c = growth(resourceList, v.upperLen).combine(resourceAdd, callback)
	case nativeTextStream:
		v.kind = resourceTextStreamKind
		v.upperLen = resourceConst(textStreamLimit + 1)
		v.stableLen = true // traversal byte limit, not a current length
	case nativeJSONStream:
		v.kind = resourceJSONStreamKind
		v.upperLen = resourceConst(jsonStreamByteLimit + 1)
		v.stableLen = true
	default:
		if op != nativeZero {
			c = resourceCosts{}
		}
	}
	return v, c
}
