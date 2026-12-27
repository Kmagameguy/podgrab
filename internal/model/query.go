package model

import "math"

type Pagination struct {
	Page         int `json:"page"`
	Count        int `json:"count"`
	NextPage     int `json:"nextPage"`
	PreviousPage int `json:"previousPage"`
	TotalCount   int `json:"totalCount"`
	TotalPages   int `json:"totalPages"`
}

type EpisodeSort string

const (
	RELEASE_ASC   EpisodeSort = "release_asc"
	RELEASE_DESC  EpisodeSort = "release_desc"
	DURATION_ASC  EpisodeSort = "duration_asc"
	DURATION_DESC EpisodeSort = "duration_desc"
)

type EpisodesFilter struct {
	Pagination
	IsDownloaded *string     `json:"isDownloaded"`
	IsPlayed     *string     `json:"isPlayed"`
	Sorting      EpisodeSort `json:"sorting"`
	Q            string      `json:"q"`
	TagIds       []string    `json:"tagIds"`
	PodcastIds   []string    `json:"podcastIds"`
}

func (filter *EpisodesFilter) VerifyPaginationValues() {
	if filter.Count == 0 {
		filter.Count = 20
	}
	if filter.Page == 0 {
		filter.Page = 1
	}
	if filter.Sorting == "" {
		filter.Sorting = RELEASE_DESC
	}
}

func (filter *EpisodesFilter) SetCounts(totalCount int64) {
	totalPages := int(math.Ceil(float64(totalCount) / float64(filter.Count)))
	nextPage, previousPage := 0, 0
	if filter.Page < totalPages {
		nextPage = filter.Page + 1
	}
	if filter.Page > 1 {
		previousPage = filter.Page - 1
	}
	filter.NextPage = nextPage
	filter.PreviousPage = previousPage
	filter.TotalCount = int(totalCount)
	filter.TotalPages = totalPages
}
