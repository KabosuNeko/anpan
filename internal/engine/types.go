package engine

type BakeProgress struct {
	DownloadedBytes float64
	TotalBytes      *float64
	Speed           float64
	ETA             float64
	Part            int // counted from 0
	TotalParts      int
	PlaylistItem    int
	PlaylistTotal   int
	Connections     int
	Seeders         *int
	// For a batch of files: how many are finished, and the overall progress from 0 to 1.
	FilesDone  int
	FilesTotal int
	Fraction   float64
}

type BakeHandlers struct {
	OnProgress   func(progress BakeProgress)
	OnProcessing func()
	// OnSeedProgress receives aria2c seeding status; DownloadedBytes then holds the uploaded total.
	OnSeedProgress func(progress BakeProgress)
}
