using System.Globalization;
using System.Net;
using System.Text.Json;

namespace H_BetterBot;

/// <summary>One line of a list of steps, as the page marks it.</summary>
public enum H_Line { Wait, Now, Done, Fail }

/// <summary>
/// Updates of this app from the project's GitHub releases: at start and once a day (a switch turns it off), a strip
/// under the bar and one tray notice per version, then download, check (signature + checksum), restart.
/// </summary>
public sealed partial class H_App
{
    static readonly string[] AppUpdateLineTexts = ["Download", "Check the download", "Restart the app"];

    H_Release? latest;
    DateTimeOffset releaseAskedAt;
    string? releaseProblem;   // why GitHub gave no release the last time it was asked
    Task<H_Release?>? askingForRelease;
    bool checking;
    string? updatesMessage;
    bool installing;
    string? installError;
    readonly H_Line[] installLines = new H_Line[3];
    double installProgress;
    bool laterThisRun;
    string? stripApp; // the app version the strip offers (a skipped one only after a check by hand)
    string? updatedTo;
    string? updatedNotes;

    H_Release? AppUpdate => latest != null && H_Updater.IsNewer(latest.Version, H_Updater.Installed) ? latest : null;

    /// <summary>
    /// The project's latest release: the app's own update, the robot's files and the phone app all come from it. An answer
    /// counts for an hour, a failed try for five minutes; [now] always asks GitHub. The answer before stays when a new one
    /// fails, and releaseProblem says why.
    /// </summary>
    Task<H_Release?> ReleaseAsync(bool now = false)
    {
        if (askingForRelease is { IsCompleted: false }) return askingForRelease;
        var counts = releaseProblem == null ? TimeSpan.FromHours(1) : TimeSpan.FromMinutes(5);
        if (!H_Updater.Enabled || (!now && DateTimeOffset.Now - releaseAskedAt < counts)) return Task.FromResult(latest);
        return askingForRelease = AskForReleaseAsync();
    }

    async Task<H_Release?> AskForReleaseAsync()
    {
        const string none = "GitHub has no H Better Bot release yet. Try again later.";
        releaseAskedAt = DateTimeOffset.Now;
        try
        {
            latest = await H_Updater.LatestAsync() ?? latest;
            releaseProblem = latest == null ? none : null;
        }
        catch (Exception e) when (e is HttpRequestException or TaskCanceledException or JsonException)
        {
            // GitHub answers 404 while the repository has no published release (or isn't public yet): that isn't the internet
            releaseProblem = (e as HttpRequestException)?.StatusCode switch
            {
                HttpStatusCode.NotFound => none,
                { } code => $"GitHub couldn't answer the check right now ({(int)code}). Try again later.",
                null => "Couldn't reach GitHub. Check the internet connection and try again.",
            };
        }
        return latest;
    }

    public async void CheckForUpdatesByHand()
    {
        OpenWindow();
        ShowPage(H_Page.Updates);
        await CheckForUpdatesAsync(byHand: true);
    }

    /// <summary>
    /// The update buttons on the robot's own System page, and the microphone for its Remote Control page. A page only says
    /// one of these words: versions, files and questions stay here, and what takes time or asks something opens on the app's
    /// own pages.
    /// </summary>
    public async void OnRobotPageMessage(string word)
    {
        if (word == "microphone.off") StopMicrophone();
        if (page != H_Page.Robot) return;
        switch (word)
        {
            case "microphone.on": StartMicrophone(); break;
            case "microphones": TellMicrophones(); break;
            case { } use when use.StartsWith("microphone.use "): UseMicrophone(use["microphone.use ".Length..]); break;
            case "updates": TellRobotPage(); break;
            case "updates.check": await CheckForUpdatesAsync(byHand: true, onRobotPage: true); break;
            case "updates.install": InstallAppUpdate(); break;
            case "updates.robot":
                OpenRobotUpdate();
                AskAwayUpdate();
                break;
        }
    }

    void TellRobotPage()
    {
        if (page != H_Page.Robot) return;
        form.TellRobotPage(JsonSerializer.Serialize(new
        {
            updates = new
            {
                checking,
                message = updatesMessage,
                lastChecked = LastChecked,
                app = new { version = H_Updater.Installed, available = AppUpdate?.Version, installing },
                robot = new { version = robot?.Status?.Version, available = RobotUpdateVersion(), locked = RobotUpdateLocked(), updating = awayUpdate == H_AwayUpdate.Working },
            },
        }, PageJson));
    }

    string? LastChecked => settings.LastUpdateCheck == default ? null : settings.LastUpdateCheck.ToLocalTime().ToString("MMM d, yyyy, h:mm tt", CultureInfo.InvariantCulture);

    async Task CheckForUpdatesAsync(bool byHand, bool onRobotPage = false)
    {
        if (checking) return;
        var stripShown = !laterThisRun && (stripApp != null || RobotUpdateVersion() != null);
        if (!byHand && (!settings.CheckForUpdates || DateTimeOffset.Now - settings.LastUpdateCheck < TimeSpan.FromHours(23))) return;
        if (!H_Updater.Enabled)
        {
            if (byHand) updatesMessage = "Update checks aren't set up in this build of the app.";
            Publish();
            return;
        }
        checking = true;
        updatesMessage = null;
        Publish();
        try { await ReleaseAsync(now: true); }
        finally { checking = false; }
        if (releaseProblem == null)
        {
            settings.LastUpdateCheck = DateTimeOffset.Now;
            settings.Save();
        }
        if (byHand) updatesMessage = releaseProblem ?? (AppUpdate == null ? $"H Better Bot {H_Updater.Installed} is the newest version." : null);

        // the robot's page shows what was found right at the button; a strip coming up over it would only push it down
        if (byHand) laterThisRun = onRobotPage && !stripShown;
        if (AppUpdate is { } update && (byHand || update.Version != settings.SkippedVersion))
        {
            stripApp = update.Version;
            if (settings.AnnouncedVersion != update.Version)
            {
                settings.AnnouncedVersion = update.Version;
                settings.Save();
                Announce($"H Better Bot {update.Version} is available.", () => ShowPage(H_Page.Updates));
            }
        }
        else
        {
            stripApp = null;
        }
        RefreshUpdateStrip();
        Publish();
    }

    public void UpdateLater()
    {
        laterThisRun = true;
        RefreshUpdateStrip();
    }

    void SkipUpdate()
    {
        if (AppUpdate == null) return;
        settings.SkippedVersion = AppUpdate.Version;
        settings.Save();
        stripApp = null;
        RefreshUpdateStrip();
        Publish();
    }

    /// <summary>
    /// The version the robot can get: the latest release's, when that has the robot's files, so the install page finds what
    /// it offers. --robot-files stands in for the release in development.
    /// </summary>
    string? RobotBuildVersion => options.RobotFiles != null ? RobotFilesVersion(options.RobotFiles)
        : latest != null && latest.Assets.ContainsKey(H_Updater.RobotAsset(latest.Version)) ? latest.Version : null;

    /// <summary>The same when it is newer than what the app's robot runs, else null.</summary>
    string? RobotUpdateVersion() =>
        robot?.Status?.Version is { Length: > 0 } running && RobotBuildVersion is { } offered && H_Updater.IsNewer(offered, running) ? offered : null;

    /// <summary>
    /// The strip and the tray notice. Called after every update check and whenever the robot's state is refreshed (its
    /// version comes with the route). The app's own update comes first; the robot's is announced once per version.
    /// </summary>
    void RefreshUpdateStrip()
    {
        // the release is kept only in memory and the daily check may have run before this start (right after the app
        // updated itself, for one): with a robot there the app asks GitHub by itself, so the robot's update still shows
        if (latest == null && settings.CheckForUpdates && options.RobotFiles == null && robot?.Status != null &&
            H_Updater.Enabled && DateTimeOffset.Now - releaseAskedAt > TimeSpan.FromHours(1))
            _ = ReleaseForRobotAsync();
        var robotVersion = RobotUpdateVersion();
        // the strip leaves the robot out while Set up robot is open (it offers the install itself) and while the robot updates
        form.ShowUpdateStrip(laterThisRun ? null : stripApp, laterThisRun || page == H_Page.Setup || awayUpdate == H_AwayUpdate.Working ? null : robotVersion);
        if (robotVersion != null && stripApp == null && settings.AnnouncedRobotVersion != robotVersion)
        {
            settings.AnnouncedRobotVersion = robotVersion;
            settings.Save();
            Announce($"H Better Bot {robotVersion} is ready for your robot.", () => ShowPage(H_Page.Updates));
        }
    }

    async Task ReleaseForRobotAsync()
    {
        if (await ReleaseAsync() == null) return;
        RefreshUpdateStrip();
        Publish();
    }

    /// <summary>The strip's Update the robot: the install page at home; away the Updates page starts it.</summary>
    public void OpenRobotUpdate()
    {
        OpenWindow();
        ShowPage(robot != null && reachable && !robot.ViaRelay ? H_Page.Setup : H_Page.Updates);
    }

    public async void InstallAppUpdate()
    {
        if (AppUpdate is not { } release || installing) return;
        OpenWindow();
        ShowPage(H_Page.Updates);
        installing = true;
        installError = null;
        installProgress = 0;
        Array.Clear(installLines);
        installLines[0] = H_Line.Now;
        Publish();
        try
        {
            var sums = await H_Updater.VerifiedSumsAsync(release);
            var zip = await H_Updater.DownloadAsync(release, H_Updater.WindowsAsset(release.Version), sums, new H_PageProgress(p =>
            {
                installProgress = p;
                Publish();
            }));
            installLines[0] = H_Line.Done;
            // the signature was checked before the download, the checksum while it came in
            installLines[1] = H_Line.Done;
            installLines[2] = H_Line.Now;
            Publish();
            settings.UpdateNotes = release.Notes;
            settings.Save();
            H_Updater.InstallAndRestart(zip, options.DataFolder != null ? $"--data \"{options.DataFolder}\"" : "");
            Quit();
        }
        catch (InvalidDataException)
        {
            InstallFailed("The download did not pass our check and was thrown away. Nothing was changed.");
        }
        catch (Exception e) when (e is HttpRequestException or TaskCanceledException)
        {
            InstallFailed("The download stopped. Check the internet connection and try again.");
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            InstallFailed(installLines[2] == H_Line.Now
                ? "The app couldn't replace its own file. Move H_BetterBot.exe to a folder you can change (like Documents), start it from there and try again."
                : "The download couldn't be saved. Check that this PC has free space, then try again.");
        }
        finally
        {
            installing = form.Quitting;
        }
    }

    void InstallFailed(string message)
    {
        installing = false;
        installError = message;
        for (var i = 0; i < installLines.Length; i++)
            if (installLines[i] == H_Line.Now) installLines[i] = H_Line.Fail;
        Publish();
    }

    /// <summary>The first start after an update: "Updated to x" with the notes the old version kept.</summary>
    void ShowUpdatedNote()
    {
        updatedTo = H_Updater.Installed;
        updatedNotes = settings.UpdateNotes;
        settings.UpdateNotes = null;
        settings.Save();
        page = H_Page.Updates;
        robotOpensByItself = false; // the notes stay until the user has seen them
    }

    object UpdatesSnapshot()
    {
        return new
        {
            checking,
            message = updatesMessage,
            lastChecked = LastChecked,
            app = new
            {
                version = H_Updater.Installed,
                available = AppUpdate?.Version,
                skipped = AppUpdate != null && AppUpdate.Version == settings.SkippedVersion,
                notes = AppUpdate?.Notes,
                installing,
                progress = installProgress,
                error = installError,
                lines = AppUpdateLineTexts.Select((t, i) => new { text = t, state = installLines[i] }),
            },
            robot = new
            {
                known = robot != null,
                version = robot?.Status?.Version,
                available = RobotUpdateVersion(),
                // at home the install page sends the files; away the robot fetches them itself
                home = robot != null && reachable && !robot.ViaRelay,
                away = robot != null && reachable && robot.ViaRelay,
                locked = RobotUpdateLocked(),
                update = new { step = awayUpdate, to = awayUpdateTo, text = awayUpdateText },
            },
            phones = new
            {
                known = phoneRows.Values.Count(r => r.Checked),
                behind = phoneRows.Values.Count(r => PhoneAppIsNewer(r)),
            },
            updated = updatedTo == null ? null : new { version = updatedTo, notes = updatedNotes },
        };
    }
}
