package keepitsafe.pullrequest

import rego.v1

default allow := false

deny contains "Infrastructure changes need owner review" if {
	some file in input.files
	startswith(file.path, "infrastructure/")
}

allow if {
	input.all_checks_passed
	count(deny) == 0
	input.risk_score <= 30
}
