package job

import corecharacter "github.com/witchcraze/party2re/internal/core/character"

// ChangeContext holds character state, milestones, inventory, and equipment
// necessary to evaluate legacy job requirements (_data.cgi @jobs conditions).
type ChangeContext struct {
	Level            int
	Gender           corecharacter.Gender
	CurrentJobID     string
	OldJobID         string
	SP               int
	JobLevel         int
	PvPWins          int
	HeroCount        int
	CasinoWins       int
	MonsterKills     int
	MaoCount         int
	AllJobsMastered  bool
	HasRequiredItem  bool
	HasEquippedArmor bool
}

// isNeedJob reports whether CurrentJobID or OldJobID matches any of the specified job IDs.
// Matches legacy Party2 _data.cgi:303-309 sub _is_need_job.
func isNeedJob(ctx ChangeContext, jobIDs []string) bool {
	for _, id := range jobIDs {
		if ctx.CurrentJobID == id || ctx.OldJobID == id {
			return true
		}
	}
	return false
}

// ValidateRequirements checks whether a character satisfies all legacy conditions
// for changing to the target job (_data.cgi lines 14-301).
func ValidateRequirements(target Definition, ctx ChangeContext) error {
	if target.ID == "" || target.ID == "starter" {
		return ErrJobUnavailable
	}
	if ctx.Level < MinimumChangeLevel {
		return ErrJobUnavailable
	}
	if target.RequiredGender != "" && target.RequiredGender != ctx.Gender {
		return ErrJobUnavailable
	}

	switch target.ID {
	case "job-73": // すっぴん: sub { -f "$userdir/$id/comp_job_flag.cgi" }
		if !ctx.AllJobsMastered {
			return ErrJobUnavailable
		}
		return nil

	case "job-70": // 天竜人: sub { &_is_need_job(70) }
		if !isNeedJob(ctx, []string{"job-70"}) {
			return ErrJobUnavailable
		}
		return nil

	case "job-49": // たまねぎ剣士: sub { &_is_need_job(49) || $m{sp} >= 300 }
		if isNeedJob(ctx, []string{"job-49"}) || ctx.SP >= 300 {
			return nil
		}
		return ErrJobUnavailable

	case "job-21": // バーサーカー: sub { $m{kill_m} > 200 && &_is_need_job( 1, 4, 12, 21 ) }
		if ctx.MonsterKills > 200 && isNeedJob(ctx, target.RequiredJobIDs) {
			return nil
		}
		return ErrJobUnavailable

	case "job-22": // 暗黒騎士: sub { $m{kill_p} > 50 && &_is_need_job( 2, 3, 17, 20, 22, 52 ) }
		if ctx.PvPWins > 50 && isNeedJob(ctx, target.RequiredJobIDs) {
			return nil
		}
		return ErrJobUnavailable

	case "job-52": // 魔人: sub { $m{kill_m} > 1000 && &_is_need_job( 1, 21, 25, 52 ) }
		if ctx.MonsterKills > 1000 && isNeedJob(ctx, target.RequiredJobIDs) {
			return nil
		}
		return ErrJobUnavailable

	case "job-74": // 剣闘士: sub { &_is_need_job(74) || ( &_is_need_job( 2, 3, 4, 8 ) && $m{kill_p} > 30 ) }
		if isNeedJob(ctx, []string{"job-74"}) {
			return nil
		}
		if ctx.PvPWins > 30 && isNeedJob(ctx, []string{"job-02", "job-03", "job-04", "job-08"}) {
			return nil
		}
		return ErrJobUnavailable

	case "job-77": // 双剣士: sub { &_is_need_job(77) || ( $m{kill_m} > 1500 && &_is_need_job( 2, 24, 28 ) ) }
		if isNeedJob(ctx, []string{"job-77"}) {
			return nil
		}
		if ctx.MonsterKills > 1500 && isNeedJob(ctx, []string{"job-02", "job-24", "job-28"}) {
			return nil
		}
		return ErrJobUnavailable

	case "job-78": // トレジャーハンター: sub { &_is_need_job(78) || ( $m{job_lv} >= 50 && &_is_need_job( 7, 8, 9, 26, 50 ) ) }
		if isNeedJob(ctx, []string{"job-78"}) {
			return nil
		}
		if ctx.JobLevel >= 50 && isNeedJob(ctx, []string{"job-07", "job-08", "job-09", "job-26", "job-50"}) {
			return nil
		}
		return ErrJobUnavailable

	case "job-81": // 海賊: sub { &_is_need_job(81) || ( &_is_need_job( 1, 9, 21, 25, 43, 74 ) && $m{ite} eq '68' ) }
		if isNeedJob(ctx, []string{"job-81"}) {
			return nil
		}
		if ctx.HasRequiredItem && isNeedJob(ctx, []string{"job-01", "job-09", "job-21", "job-25", "job-43", "job-74"}) {
			return nil
		}
		return ErrJobUnavailable

	case "job-84": // 炎闘士: sub { &_is_need_job(84) || (&_is_need_job(1,4,25,30,) && $m{arm} eq '29') }
		if isNeedJob(ctx, []string{"job-84"}) {
			return nil
		}
		if ctx.HasEquippedArmor && isNeedJob(ctx, []string{"job-01", "job-04", "job-25", "job-30"}) {
			return nil
		}
		return ErrJobUnavailable

	case "job-34": // 勇者: sub { &_is_need_job(34) || ( $m{ite} eq '28' && $m{hero_c} >= 5 ) }
		if isNeedJob(ctx, []string{"job-34"}) {
			return nil
		}
		if ctx.HasRequiredItem && ctx.HeroCount >= 5 {
			return nil
		}
		return ErrJobUnavailable

	case "job-35": // 魔王: sub { &_is_need_job(35) || ( $m{ite} eq '29' && $m{mao_c} >= 1 ) }
		if isNeedJob(ctx, []string{"job-35"}) {
			return nil
		}
		if ctx.HasRequiredItem && ctx.MaoCount >= 1 {
			return nil
		}
		return ErrJobUnavailable

	case "job-46": // ギャンブラー: sub { &_is_need_job(46) || ( $m{ite} eq '39' && $m{cas_c} >= 10 ) }
		if isNeedJob(ctx, []string{"job-46"}) {
			return nil
		}
		if ctx.HasRequiredItem && ctx.CasinoWins >= 10 {
			return nil
		}
		return ErrJobUnavailable

	case "job-33": // 賢者: sub { &_is_need_job( 8, 33 ) || $m{ite} eq '27' }
		if isNeedJob(ctx, []string{"job-08", "job-33"}) || ctx.HasRequiredItem {
			return nil
		}
		return ErrJobUnavailable
	}

	// General item-gated job (sub { &_is_need_job(X) || $m{ite} eq '...' })
	if target.RequiredItemID != "" {
		if isNeedJob(ctx, []string{target.ID}) || ctx.HasRequiredItem {
			return nil
		}
		return ErrJobUnavailable
	}

	// General prerequisite tree jobs (sub { &_is_need_job(...) })
	if len(target.RequiredJobIDs) > 0 {
		if !isNeedJob(ctx, target.RequiredJobIDs) {
			return ErrJobUnavailable
		}
		return nil
	}

	// Base jobs with no requirements (sub { 1 })
	return nil
}

// IsItemExempt reports whether the change waives consumption (job_change.cgi:164–179).
func IsItemExempt(targetID, currentJobID, oldJobID string) bool {
	if currentJobID == targetID || oldJobID == targetID {
		return true
	}
	if (targetID == "job-33" || targetID == "job-46") && (currentJobID == "job-08" || oldJobID == "job-08") {
		return true
	}
	return false
}

// IsArmorConsumed returns whether changing to 炎闘士 (job-84) consumes equipped armor-29.
// Matches legacy Party2 job_change.cgi:181-188:
// Unless already 炎闘士 (_is_need_job(84)), equipped armor 29 is consumed.
func IsArmorConsumed(targetID, currentJobID, oldJobID string) bool {
	if targetID != "job-84" {
		return false
	}
	if currentJobID == "job-84" || oldJobID == "job-84" {
		return false
	}
	return true
}

// RequiresItemPossession reports whether changing to target requires possessing
// its required item in inventory.
// Matches legacy _data.cgi requirements:
// - Bypassed if character is or was already the target job (_is_need_job(target))
// - 賢者 (job-33) bypasses item requirement if character is or was 遊び人 (job-08)
// - ギャンブラー (job-46) still requires item-039 even if coming from 遊び人 (job-08)
// - job-84 uses armor, not standard item
func RequiresItemPossession(target Definition, currentJobID, oldJobID string) bool {
	reqItem := target.RequiredItemID
	if reqItem == "" || target.ID == "job-84" {
		return false
	}
	if currentJobID == target.ID || oldJobID == target.ID {
		return false
	}
	if target.ID == "job-33" && (currentJobID == "job-08" || oldJobID == "job-08") {
		return false
	}
	return true
}
