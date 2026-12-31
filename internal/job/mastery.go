package job

import (
	"context"

	corebattle "github.com/witchcraze/party2re/internal/core/battle"
)

const (
	TotalMasteryJobs         = 87
	CompletionJobMasterTitle = "ジョブマスター"
)

type JobStatus string

const (
	JobStatusUnlearned JobStatus = "unlearned"
	JobStatusLearning  JobStatus = "learning"
	JobStatusMastered  JobStatus = "mastered"
)

type JobProgress struct {
	JobID     string    `json:"job_id"`
	JobName   string    `json:"job_name"`
	Icon      string    `json:"icon"` // asset ID; a job never held keeps its look to itself (job_master.cgi:37)
	Status    JobStatus `json:"status"`
	CurrentSP int       `json:"current_sp"`
	MasterSP  int       `json:"master_sp"`
}

type CharacterJobMastery struct {
	CharacterID       string        `json:"character_id"`
	MasteryPercentage int           `json:"mastery_percentage"`
	MasteredCount     int           `json:"mastered_count"`
	LearningCount     int           `json:"learning_count"`
	UnlearnedCount    int           `json:"unlearned_count"`
	AllJobsMastered   bool          `json:"all_jobs_mastered"`
	CompletionTitle   string        `json:"completion_title,omitempty"`
	Jobs              []JobProgress `json:"jobs"`
}

// CalculateMasteryPercentage computes the legacy completion percentage:
// $count += $is_master ? 1 : 0.5;
// $comp_par = int($count / ($#jobs-1) * 100);
// $comp_par = 100 if $comp_par > 100;
func CalculateMasteryPercentage(masteredCount, learningCount, totalJobs int) int {
	if totalJobs <= 1 {
		return 0
	}
	count := float64(masteredCount) + 0.5*float64(learningCount)
	denominator := float64(totalJobs - 1)
	percentage := int(count / denominator * 100.0)
	if percentage > 100 {
		return 100
	}
	if percentage < 0 {
		return 0
	}
	return percentage
}

// GetJobMastery returns the character's mastery progress across all 87 catalog jobs.
func (s *Service) GetJobMastery(ctx context.Context, characterID string) (CharacterJobMastery, error) {
	char, err := s.characters.FindByID(ctx, characterID)
	if err != nil {
		return CharacterJobMastery{}, err
	}

	jobState, err := s.loadState(ctx, char)
	if err != nil {
		return CharacterJobMastery{}, err
	}

	definitions := s.ListDefinitions()
	jobsProgress := make([]JobProgress, 0, TotalMasteryJobs)

	masteredCount := 0
	learningCount := 0
	unlearnedCount := 0

	for _, def := range definitions {
		if def.ID == "" || def.ID == "starter" {
			continue
		}

		var status JobStatus
		icon := def.Appearance(char.Gender)
		currentSP, saved := jobState.SavedSP(def.ID)

		if jobState.IsMastered(def.ID) {
			status = JobStatusMastered
			masteredCount++
		} else if saved {
			status = JobStatusLearning
			learningCount++
		} else {
			status, icon = JobStatusUnlearned, corebattle.UnknownAppearance
			unlearnedCount++
		}

		jobsProgress = append(jobsProgress, JobProgress{
			JobID:     def.ID,
			JobName:   def.Name,
			Icon:      icon,
			Status:    status,
			CurrentSP: currentSP,
			MasterSP:  def.MasterySP,
		})
	}

	totalRealJobs := len(jobsProgress)
	masteryPercentage := CalculateMasteryPercentage(masteredCount, learningCount, totalRealJobs)

	completionTitle := ""
	if jobState.AllJobsMastered {
		completionTitle = CompletionJobMasterTitle
	}

	return CharacterJobMastery{
		CharacterID:       characterID,
		MasteryPercentage: masteryPercentage,
		MasteredCount:     masteredCount,
		LearningCount:     learningCount,
		UnlearnedCount:    unlearnedCount,
		AllJobsMastered:   jobState.AllJobsMastered,
		CompletionTitle:   completionTitle,
		Jobs:              jobsProgress,
	}, nil
}
