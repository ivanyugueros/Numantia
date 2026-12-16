package keepitsafe.gate

import rego.v1

# Only this embedded module can issue an approval. Repository code runs in
# separate evaluators and contributes findings, never replacements for facts.
default decision := "block"

clean if {
	input.complete
	input.has_deterministic
	input.prior_flag == false
	input.all_checks_passed
	count(input.checks) > 0
	every check in input.checks {
		check.status == "pass"
	}
}

low_risk if {
	clean
	input.verified_docs
	input.risk_score <= input.max_low
	input.draft == false
	input.same_repository
	input.base_branch == input.target_branch
	input.changed_files <= 3
	input.additions + input.deletions <= 30
}

decision := "approve" if {
	low_risk
	input.auto_approve
	input.already_attempted == false
}

decision := "review" if {
	clean
	not low_risk
}

decision := "review" if {
	low_risk
	input.auto_approve == false
}

decision := "review" if {
	low_risk
	input.already_attempted
}
