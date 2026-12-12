// Package style resolves the generated selector program in specificity and source order.
//
//go:generate node compile.mjs
package style

import "encoding/json"

type test struct {
	Op  string
	Any []rule
}

type rule struct {
	Page       string
	Tests      []test
	Conditions []string
	Decl       [][2]string
}

type stylesheet struct {
	Rules  []rule
	Colors [2]string
	Pulse  [][3]float64
}

var program = decode()

func decode() stylesheet {
	var program stylesheet
	if err := json.Unmarshal([]byte(sheet), &program); err != nil {
		panic(err)
	}
	var viewerRules []rule
	if err := json.Unmarshal([]byte(pages), &viewerRules); err != nil {
		panic(err)
	}
	program.Rules = append(program.Rules, viewerRules...)
	return program
}
