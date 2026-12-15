package tmdb

import "encoding/json"

// Response models, limited to the fields mget consumes. Strings use "" for
// absent values; pointers are used only where zero is meaningful and must be
// distinguished from absent (ratings, cast order). JSON null arrays decode as
// nil slices, which callers treat as empty.

// SearchResults is a page of movie or TV search hits.
type SearchResults struct {
	TotalResults int            `json:"total_results"`
	Results      []SearchResult `json:"results"`
}

// SearchResult is a movie or TV hit. TV field names (name, original_name,
// first_air_date) are folded onto the movie ones during decoding.
type SearchResult struct {
	ID            int64
	Title         string
	OriginalTitle string
	ReleaseDate   string
	Overview      string
	PosterPath    string
	VoteAverage   *float64
}

func (r *SearchResult) UnmarshalJSON(data []byte) error {
	var raw struct {
		ID            int64    `json:"id"`
		Title         string   `json:"title"`
		Name          string   `json:"name"`
		OriginalTitle string   `json:"original_title"`
		OriginalName  string   `json:"original_name"`
		ReleaseDate   string   `json:"release_date"`
		FirstAirDate  string   `json:"first_air_date"`
		Overview      string   `json:"overview"`
		PosterPath    string   `json:"poster_path"`
		VoteAverage   *float64 `json:"vote_average"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*r = SearchResult{
		ID:            raw.ID,
		Title:         firstNonEmpty(raw.Title, raw.Name),
		OriginalTitle: firstNonEmpty(raw.OriginalTitle, raw.OriginalName),
		ReleaseDate:   firstNonEmpty(raw.ReleaseDate, raw.FirstAirDate),
		Overview:      raw.Overview,
		PosterPath:    raw.PosterPath,
		VoteAverage:   raw.VoteAverage,
	}
	return nil
}

type Movie struct {
	ID                  int64            `json:"id"`
	Title               string           `json:"title"`
	OriginalTitle       string           `json:"original_title"`
	Tagline             string           `json:"tagline"`
	Overview            string           `json:"overview"`
	ReleaseDate         string           `json:"release_date"`
	Runtime             int              `json:"runtime"`
	PosterPath          string           `json:"poster_path"`
	BackdropPath        string           `json:"backdrop_path"`
	VoteAverage         *float64         `json:"vote_average"`
	VoteCount           *int64           `json:"vote_count"`
	IMDbID              string           `json:"imdb_id"`
	Genres              []Named          `json:"genres"`
	ProductionCompanies []Named          `json:"production_companies"`
	ProductionCountries []Named          `json:"production_countries"`
	SpokenLanguages     []SpokenLanguage `json:"spoken_languages"`
	Collection          *CollectionRef   `json:"belongs_to_collection"`
	Credits             Credits          `json:"credits"`
	Videos              VideoResults     `json:"videos"`
	Images              ImageResults     `json:"images"`
	ReleaseDates        struct {
		Results []ReleaseDateCountry `json:"results"`
	} `json:"release_dates"`
	Keywords struct {
		Keywords []Named `json:"keywords"`
	} `json:"keywords"`
}

// Named is any TMDB object where only the display name matters.
type Named struct {
	Name string `json:"name"`
}

type SpokenLanguage struct {
	Name        string `json:"name"`
	EnglishName string `json:"english_name"`
}

type CollectionRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type Collection struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Overview string `json:"overview"`
}

type Credits struct {
	Cast []CastMember `json:"cast"`
	Crew []CrewMember `json:"crew"`
}

type CastMember struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Character   string `json:"character"`
	Order       *int   `json:"order"`
	ProfilePath string `json:"profile_path"`
}

type CrewMember struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Job  string `json:"job"`
}

type VideoResults struct {
	Results []Video `json:"results"`
}

type Video struct {
	Key  string `json:"key"`
	Site string `json:"site"`
	Type string `json:"type"`
}

type ImageResults struct {
	Posters   []Image `json:"posters"`
	Backdrops []Image `json:"backdrops"`
	Logos     []Image `json:"logos"`
}

type Image struct {
	FilePath    string  `json:"file_path"`
	Width       int     `json:"width"`
	VoteAverage float64 `json:"vote_average"`
	// Language is the ISO 639-1 code; "" means language-neutral.
	Language string `json:"iso_639_1"`
}

type ReleaseDateCountry struct {
	Country      string `json:"iso_3166_1"`
	ReleaseDates []struct {
		Certification string `json:"certification"`
	} `json:"release_dates"`
}

type TVShow struct {
	ID                  int64           `json:"id"`
	Name                string          `json:"name"`
	OriginalName        string          `json:"original_name"`
	Overview            string          `json:"overview"`
	FirstAirDate        string          `json:"first_air_date"`
	Status              string          `json:"status"`
	OriginalLanguage    string          `json:"original_language"`
	PosterPath          string          `json:"poster_path"`
	BackdropPath        string          `json:"backdrop_path"`
	VoteAverage         *float64        `json:"vote_average"`
	VoteCount           *int64          `json:"vote_count"`
	EpisodeRunTime      []int           `json:"episode_run_time"`
	Genres              []Named         `json:"genres"`
	ProductionCompanies []Named         `json:"production_companies"`
	OriginCountry       []string        `json:"origin_country"`
	Seasons             []SeasonSummary `json:"seasons"`
	Networks            []Named         `json:"networks"`
	Credits             Credits         `json:"credits"`
	Videos              VideoResults    `json:"videos"`
	Images              ImageResults    `json:"images"`
	ContentRatings      struct {
		Results []ContentRating `json:"results"`
	} `json:"content_ratings"`
	ExternalIDs ExternalIDs `json:"external_ids"`
	Keywords    struct {
		Results []Named `json:"results"`
	} `json:"keywords"`
}

type SeasonSummary struct {
	Name         string `json:"name"`
	SeasonNumber int    `json:"season_number"`
	PosterPath   string `json:"poster_path"`
}

type ContentRating struct {
	Country string `json:"iso_3166_1"`
	Rating  string `json:"rating"`
}

type ExternalIDs struct {
	IMDbID string `json:"imdb_id"`
	TVDBID int64  `json:"tvdb_id"`
}

type Season struct {
	PosterPath string       `json:"poster_path"`
	Episodes   []Episode    `json:"episodes"`
	Images     ImageResults `json:"images"`
}

type Episode struct {
	ID            int64        `json:"id"`
	Name          string       `json:"name"`
	Overview      string       `json:"overview"`
	EpisodeNumber int          `json:"episode_number"`
	SeasonNumber  int          `json:"season_number"`
	AirDate       string       `json:"air_date"`
	StillPath     string       `json:"still_path"`
	VoteAverage   *float64     `json:"vote_average"`
	VoteCount     *int64       `json:"vote_count"`
	Runtime       int          `json:"runtime"`
	Crew          []CrewMember `json:"crew"`
	GuestStars    []CastMember `json:"guest_stars"`
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
