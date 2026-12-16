package keepitsafe.gate_test

import data.keepitsafe.gate.decision
import rego.v1

base := {
	"complete": true,
	"has_deterministic": true,
	"prior_flag": false,
	"all_checks_passed": true,
	"checks": [{"status": "pass"}],
	"verified_docs": true,
	"risk_score": 30,
	"max_low": 30,
	"draft": false,
	"same_repository": true,
	"base_branch": "main",
	"target_branch": "main",
	"changed_files": 3,
	"additions": 18,
	"deletions": 12,
	"auto_approve": true,
	"already_attempted": false,
}

test_eligible if {
	decision == "approve" with input as base
}

test_manual if {
	every override in [{"auto_approve": false}, {"risk_score": 31}, {"draft": true}, {"same_repository": false}, {"verified_docs": false}, {"already_attempted": true}] {
		decision == "review" with input as object.union(base, override)
	}
}

test_blocked if {
	every override in [{"prior_flag": true}, {"complete": false}, {"has_deterministic": false}, {"checks": []}, {"checks": [{"status": "flag"}]}, {"checks": [{"status": "error"}]}] {
		decision == "block" with input as object.union(base, override)
	}
}

test_empty if {
	decision == "block" with input as {}
}
