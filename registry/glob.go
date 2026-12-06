package registry

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
)

const (
	MaxGlobPatternBytes    = 512
	MaxGlobCandidateRunes  = 255
	MaxGlobBraceDepth      = 4
	MaxGlobAlternatives    = 32
	MaxGlobMatchOperations = 50_000
	globCostWorkUnit       = 1_000
	globFunctionOverload   = "repository_glob_string_string"
)

type globTokenKind uint8

const (
	globLiteral globTokenKind = iota
	globAny
	globStar
	globClass
)

type globToken struct {
	kind    globTokenKind
	value   rune
	negated bool
	class   []rune
	ranges  [][2]rune
}

func MatchRepositoryGlob(pattern, candidate string) (bool, error) {
	operations := 0
	return matchRepositoryGlob(pattern, candidate, &operations)
}

func matchRepositoryGlob(pattern, candidate string, operations *int) (bool, error) {
	if err := ValidateRepositoryGlobPattern(pattern); err != nil {
		return false, err
	}
	if !validRepositoryName(candidate) {
		return false, nil
	}
	alternatives, err := expandGlobBraces(pattern)
	if err != nil {
		return false, err
	}
	candidateParts := strings.Split(candidate, "/")
	for _, part := range strings.Split(pattern, "/") {
		if part == "" {
			return false, fmt.Errorf("empty pattern path component")
		}
	}
	for _, alternative := range alternatives {
		patternParts := strings.Split(alternative, "/")
		matched, err := matchGlobParts(patternParts, candidateParts, operations)
		if err != nil {
			return false, err
		}
		if matched {
			return true, nil
		}
	}
	return false, nil
}

func ValidateRepositoryGlobPattern(pattern string) error {
	if len(pattern) == 0 || len(pattern) > MaxGlobPatternBytes || !utf8.ValidString(pattern) {
		return fmt.Errorf("glob pattern exceeds size limits or is not valid UTF-8")
	}
	alternatives, err := expandGlobBraces(pattern)
	if err != nil {
		return err
	}
	for _, alternative := range alternatives {
		parts := strings.Split(alternative, "/")
		for _, part := range parts {
			if part == "" {
				return fmt.Errorf("empty pattern path component")
			}
			if part == "**" {
				continue
			}
			if _, err := tokenizeGlobSegment(part); err != nil {
				return err
			}
		}
	}
	return nil
}

func repositoryGlobCEL(patternValue, candidateValue ref.Val) ref.Val {
	return repositoryGlobCELWithRuntime(nil, patternValue, candidateValue)
}

type repositoryGlobRuntime struct {
	err        error
	operations int
}

func repositoryGlobCELWithRuntime(runtime *repositoryGlobRuntime, patternValue, candidateValue ref.Val) ref.Val {
	pattern, ok := patternValue.(types.String)
	if !ok {
		return types.NoSuchOverloadErr()
	}
	candidate, ok := candidateValue.(types.String)
	if !ok {
		return types.NoSuchOverloadErr()
	}
	var matched bool
	var err error
	if runtime == nil {
		matched, err = MatchRepositoryGlob(string(pattern), string(candidate))
	} else if runtime.err != nil {
		return types.NewErr("invalid repository glob: %v", runtime.err)
	} else {
		matched, err = matchRepositoryGlob(string(pattern), string(candidate), &runtime.operations)
		if err != nil {
			runtime.err = err
		}
	}
	if err != nil {
		return types.NewErr("invalid repository glob: %v", err)
	}
	return types.Bool(matched)
}

type repositoryGlobCost struct{}

func (repositoryGlobCost) CallCost(function, overloadID string, args []ref.Val, _ ref.Val) *uint64 {
	if function != "glob" || overloadID != globFunctionOverload || len(args) != 2 {
		return nil
	}
	pattern, patternOK := args[0].(types.String)
	candidate, candidateOK := args[1].(types.String)
	if !patternOK || !candidateOK {
		return nil
	}
	alternatives := 1
	if expanded, err := expandGlobBraces(string(pattern)); err == nil {
		alternatives = len(expanded)
	} else {
		alternatives = MaxGlobAlternatives
	}
	work := uint64(utf8.RuneCountInString(string(pattern))+1) *
		uint64(utf8.RuneCountInString(string(candidate))+1) * uint64(alternatives)
	cost := (work + globCostWorkUnit - 1) / globCostWorkUnit
	if cost == 0 {
		cost = 1
	}
	return &cost
}

func validRepositoryName(name string) bool {
	if name == "" || !utf8.ValidString(name) || len([]rune(name)) > MaxGlobCandidateRunes ||
		strings.HasPrefix(name, "/") || strings.HasSuffix(name, "/") {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

func expandGlobBraces(pattern string) ([]string, error) {
	if err := validateGlobBraceDepth(pattern); err != nil {
		return nil, err
	}
	var alternatives []string
	if err := expandGlobSequence(pattern, &alternatives); err != nil {
		return nil, err
	}
	return alternatives, nil
}

func validateGlobBraceDepth(pattern string) error {
	depth := 0
	for i := 0; i < len(pattern); {
		switch pattern[i] {
		case '\\':
			if i+1 == len(pattern) {
				return fmt.Errorf("trailing escape")
			}
			i += 2
		case '[':
			end, err := globClassEnd(pattern, i)
			if err != nil {
				return err
			}
			i = end + 1
		case '{':
			depth++
			if depth > MaxGlobBraceDepth {
				return fmt.Errorf("brace nesting exceeds limit")
			}
			i++
		case '}':
			depth--
			if depth < 0 {
				return fmt.Errorf("unmatched closing brace")
			}
			i++
		default:
			i++
		}
	}
	if depth != 0 {
		return fmt.Errorf("unclosed brace alternative")
	}
	return nil
}

func expandGlobSequence(pattern string, output *[]string) error {
	var prefix strings.Builder
	for i := 0; i < len(pattern); {
		switch pattern[i] {
		case '\\':
			if i+1 == len(pattern) {
				return fmt.Errorf("trailing escape")
			}
			prefix.WriteByte(pattern[i])
			prefix.WriteByte(pattern[i+1])
			i += 2
		case '[':
			end, err := globClassEnd(pattern, i)
			if err != nil {
				return err
			}
			prefix.WriteString(pattern[i : end+1])
			i = end + 1
		case '{':
			end, choices, err := globBrace(pattern, i)
			if err != nil {
				return err
			}
			for _, choice := range choices {
				var joined strings.Builder
				joined.WriteString(prefix.String())
				joined.WriteString(choice)
				joined.WriteString(pattern[end+1:])
				if err := expandGlobSequence(joined.String(), output); err != nil {
					return err
				}
			}
			if len(*output) > MaxGlobAlternatives {
				return fmt.Errorf("brace expansion exceeds alternative limit")
			}
			return nil
		case '}':
			return fmt.Errorf("unmatched closing brace")
		case '*', '?':
			if i+1 < len(pattern) && pattern[i+1] == '(' {
				return fmt.Errorf("extglob syntax is unsupported")
			}
			prefix.WriteByte(pattern[i])
			i++
		case '+', '@', '!':
			if i+1 < len(pattern) && pattern[i+1] == '(' {
				return fmt.Errorf("extglob syntax is unsupported")
			}
			prefix.WriteByte(pattern[i])
			i++
		default:
			prefix.WriteByte(pattern[i])
			i++
		}
	}
	if len(*output) >= MaxGlobAlternatives {
		return fmt.Errorf("brace expansion exceeds alternative limit")
	}
	*output = append(*output, prefix.String())
	return nil
}

func globBrace(pattern string, start int) (int, []string, error) {
	depth := 0
	choiceStart := start + 1
	choices := make([]string, 0, 2)
	for i := start + 1; i < len(pattern); {
		switch pattern[i] {
		case '\\':
			if i+1 == len(pattern) {
				return 0, nil, fmt.Errorf("trailing escape")
			}
			i += 2
		case '[':
			end, err := globClassEnd(pattern, i)
			if err != nil {
				return 0, nil, err
			}
			i = end + 1
		case '{':
			depth++
			i++
		case '}':
			if depth == 0 {
				choices = append(choices, pattern[choiceStart:i])
				if len(choices) < 2 {
					return 0, nil, fmt.Errorf("brace alternatives require a comma")
				}
				for _, choice := range choices {
					if choice == "" {
						return 0, nil, fmt.Errorf("empty brace alternatives are unsupported")
					}
				}
				return i, choices, nil
			}
			depth--
			i++
		case ',':
			if depth == 0 {
				choices = append(choices, pattern[choiceStart:i])
				choiceStart = i + 1
			}
			i++
		default:
			i++
		}
	}
	return 0, nil, fmt.Errorf("unclosed brace alternative")
}

func globClassEnd(pattern string, start int) (int, error) {
	for i := start + 1; i < len(pattern); i++ {
		if pattern[i] == '\\' {
			if i+1 == len(pattern) {
				return 0, fmt.Errorf("trailing escape")
			}
			i++
			continue
		}
		if pattern[i] == ']' {
			return i, nil
		}
		if pattern[i] == '[' {
			return 0, fmt.Errorf("nested character classes are unsupported")
		}
	}
	return 0, fmt.Errorf("unclosed character class")
}

func matchGlobParts(pattern, candidate []string, operations *int) (bool, error) {
	memo := make(map[[2]int]bool)
	seen := make(map[[2]int]bool)
	var match func(int, int) (bool, error)
	match = func(patternIndex, candidateIndex int) (bool, error) {
		key := [2]int{patternIndex, candidateIndex}
		if seen[key] {
			return memo[key], nil
		}
		if err := spendGlobOperation(operations); err != nil {
			return false, err
		}
		seen[key] = true
		var matched bool
		var err error
		if patternIndex == len(pattern) {
			matched = candidateIndex == len(candidate)
		} else if pattern[patternIndex] == "**" {
			matched, err = match(patternIndex+1, candidateIndex)
			if err != nil {
				return false, err
			}
			if !matched && candidateIndex < len(candidate) && !strings.HasPrefix(candidate[candidateIndex], ".") {
				matched, err = match(patternIndex, candidateIndex+1)
				if err != nil {
					return false, err
				}
			}
		} else if candidateIndex < len(candidate) {
			tokens, err := tokenizeGlobSegment(pattern[patternIndex])
			if err != nil {
				return false, err
			}
			explicitDot := len(tokens) > 0 && tokens[0].kind == globLiteral && tokens[0].value == '.'
			segmentMatch, err := matchGlobSegment(tokens, candidate[candidateIndex], explicitDot, operations)
			if err != nil {
				return false, err
			}
			if segmentMatch {
				matched, err = match(patternIndex+1, candidateIndex+1)
				if err != nil {
					return false, err
				}
			}
		}
		memo[key] = matched
		return matched, nil
	}
	return match(0, 0)
}

func tokenizeGlobSegment(pattern string) ([]globToken, error) {
	runes := []rune(pattern)
	tokens := make([]globToken, 0, len(runes))
	for i := 0; i < len(runes); i++ {
		switch runes[i] {
		case '\\':
			if i+1 == len(runes) {
				return nil, fmt.Errorf("trailing escape")
			}
			i++
			tokens = append(tokens, globToken{kind: globLiteral, value: runes[i]})
		case '*':
			tokens = append(tokens, globToken{kind: globStar})
		case '?':
			tokens = append(tokens, globToken{kind: globAny})
		case '[':
			token, end, err := tokenizeGlobClass(runes, i)
			if err != nil {
				return nil, err
			}
			tokens = append(tokens, token)
			i = end
		case '/', ']':
			return nil, fmt.Errorf("invalid character in pattern component")
		default:
			tokens = append(tokens, globToken{kind: globLiteral, value: runes[i]})
		}
	}
	return tokens, nil
}

func tokenizeGlobClass(pattern []rune, start int) (globToken, int, error) {
	token := globToken{kind: globClass}
	i := start + 1
	if i < len(pattern) && pattern[i] == '!' {
		token.negated = true
		i++
	}
	var members []rune
	var escaped []bool
	for ; i < len(pattern) && pattern[i] != ']'; i++ {
		isEscaped := false
		if pattern[i] == '\\' {
			if i+1 == len(pattern) {
				return globToken{}, 0, fmt.Errorf("trailing escape")
			}
			i++
			isEscaped = true
		}
		members = append(members, pattern[i])
		escaped = append(escaped, isEscaped)
	}
	if i == len(pattern) || len(members) == 0 {
		return globToken{}, 0, fmt.Errorf("invalid character class")
	}
	for j := 0; j < len(members); j++ {
		if j+2 < len(members) && members[j+1] == '-' && !escaped[j+1] {
			if members[j] > members[j+2] || members[j] <= '/' && '/' <= members[j+2] {
				return globToken{}, 0, fmt.Errorf("invalid character class range")
			}
			token.ranges = append(token.ranges, [2]rune{members[j], members[j+2]})
			j += 2
			continue
		}
		if members[j] == '-' && !escaped[j] && j != 0 && j != len(members)-1 {
			return globToken{}, 0, fmt.Errorf("invalid character class range")
		}
		if members[j] == '/' {
			return globToken{}, 0, fmt.Errorf("character classes cannot include slash")
		}
		token.class = append(token.class, members[j])
	}
	return token, i, nil
}

func matchGlobSegment(pattern []globToken, candidate string, explicitDot bool, operations *int) (bool, error) {
	runes := []rune(candidate)
	if len(runes) > 0 && runes[0] == '.' && !explicitDot {
		return false, nil
	}
	memo := make(map[[2]int]bool)
	seen := make(map[[2]int]bool)
	var match func(int, int) (bool, error)
	match = func(patternIndex, candidateIndex int) (bool, error) {
		key := [2]int{patternIndex, candidateIndex}
		if seen[key] {
			return memo[key], nil
		}
		if err := spendGlobOperation(operations); err != nil {
			return false, err
		}
		seen[key] = true
		var matched bool
		var err error
		if patternIndex == len(pattern) {
			matched = candidateIndex == len(runes)
		} else if pattern[patternIndex].kind == globStar {
			matched, err = match(patternIndex+1, candidateIndex)
			if err != nil {
				return false, err
			}
			if !matched && candidateIndex < len(runes) {
				matched, err = match(patternIndex, candidateIndex+1)
				if err != nil {
					return false, err
				}
			}
		} else if candidateIndex < len(runes) && globTokenMatches(pattern[patternIndex], runes[candidateIndex]) {
			matched, err = match(patternIndex+1, candidateIndex+1)
			if err != nil {
				return false, err
			}
		}
		memo[key] = matched
		return matched, nil
	}
	return match(0, 0)
}

func globTokenMatches(token globToken, value rune) bool {
	switch token.kind {
	case globLiteral:
		return token.value == value
	case globAny:
		return value != '/'
	case globClass:
		if value == '/' {
			return false
		}
		contains := false
		for _, member := range token.class {
			contains = contains || member == value
		}
		for _, bounds := range token.ranges {
			contains = contains || bounds[0] <= value && value <= bounds[1]
		}
		return contains != token.negated
	default:
		return false
	}
}

func spendGlobOperation(operations *int) error {
	(*operations)++
	if *operations > MaxGlobMatchOperations {
		return fmt.Errorf("glob matching work exceeds limit")
	}
	return nil
}
