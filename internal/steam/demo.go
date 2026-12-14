package steam

func demoSnapshot() snapshot {
	games := []Game{
		{AppID: 4000000001, Name: "日落铁路", PlaytimeMinutes: new(2520), RecentMinutes: new(140), RecentlyPlayed: true, InLibrary: true},
		{AppID: 4000000002, Name: "微型博物馆", PlaytimeMinutes: new(780), RecentMinutes: new(35), RecentlyPlayed: true, InLibrary: true},
		{AppID: 4000000003, Name: "灯塔守夜人", PlaytimeMinutes: new(480), InLibrary: true},
		{AppID: 4000000004, Name: "窗边四季", PlaytimeMinutes: new(90), RecentMinutes: new(90), RecentlyPlayed: true, InLibrary: true},
		{AppID: 4000000005, Name: "苔藓邮局", PlaytimeMinutes: new(0), InLibrary: true},
		{AppID: 4000000006, Name: "磁带宇宙", InLibrary: true},
	}
	rankGames(games)
	return snapshot{Library: StatusAvailable, Recent: StatusAvailable, Games: games}
}

func demoAchievements(appID uint32) Achievements {
	if appID > 4000000004 {
		return Achievements{AppID: appID, Status: StatusUnavailable}
	}
	return Achievements{
		AppID: appID, Status: StatusAvailable,
		Items: []Achievement{{Name: "初次出发", Unlocked: true}, {Name: "发现一条新路线"}},
	}
}
