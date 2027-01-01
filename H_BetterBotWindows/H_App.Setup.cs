using System.Text.RegularExpressions;

namespace H_BetterBot;

/// <summary>The steps of Set up robot; Stopped shows why it can't go on, with the number of the step it stopped in.</summary>
public enum H_SetupStep { Find, Check, Signin, Install, Stopped, Done }

/// <summary>What the step's card offers.</summary>
public enum H_SetupButton { Continue, Install, Open, Close, Usb, Check, Retry }

/// <summary>
/// Set up robot: Find, Check, Sign in, Install. It reads what the robot runs before it asks for anything, stops at a
/// robot that doesn't run H Better Bot (that one gets it from the USB stick), sends the build only to a robot resting on
/// its dock, and afterwards checks that the new version really started (the robot goes back to the old one by itself
/// when it doesn't).
/// </summary>
public sealed partial class H_App
{
    static readonly string[] SetupLineTexts =
        ["Download from GitHub", "Check the files", "Send them to the robot", "Restart the robot", "Check the new version"];

    Uri? setupTarget;
    H_SetupStep setupStep = H_SetupStep.Find;
    H_SetupStep setupStoppedAt = H_SetupStep.Check;
    string setupTitle = "";
    string setupText = "";
    H_SetupButton? setupButton;
    string? setupError;
    bool setupBusy;
    bool setupInstalling;   // goes on while the user is on another page
    string? setupNewVersion;
    H_Release? setupRelease; // where that version comes from, null with --robot-files
    H_RobotClient? setupClient;
    string? setupPassword;
    bool setupRemember = true;
    bool setupNewPassword;  // the robot has no password yet: Sign in becomes Choose a password
    readonly H_Line[] setupLines = new H_Line[5];

    void StartSetup()
    {
        if (setupInstalling) return;
        setupBusy = false;
        if (setupTarget == null && robot != null && reachable && !robot.ViaRelay) setupTarget = robot.Home;
        if (setupTarget != null) _ = SetupCheckAsync();
        else SetupFind();
    }

    void SetupFind()
    {
        setupStep = H_SetupStep.Find;
        setupError = null;
        if (SearchIsStale && !searching) _ = SearchAsync();
    }

    void SetupOtherRobot()
    {
        if (setupInstalling) return;
        ForgetSetup();
        SetupFind();
        Publish();
    }

    /// <summary>
    /// Set up robot starts over with the app's own robot the next time: neither its address nor the password typed there
    /// may be left for another robot. An install that runs goes on.
    /// </summary>
    void ForgetSetup()
    {
        if (setupInstalling) return;
        setupTarget = null;
        setupClient = null;
        setupPassword = null;
        setupBusy = false; // whatever still asks the robot before drops its answer
    }

    void SetupStop(string title, string text, H_SetupButton button)
    {
        FailRunningLine();
        if (setupStep != H_SetupStep.Stopped) setupStoppedAt = setupStep;
        setupStep = H_SetupStep.Stopped;
        setupTitle = title;
        setupText = text;
        setupButton = button;
        setupBusy = false;
        Publish();
    }

    /// <summary>The install didn't get far enough to change anything: it can be started again.</summary>
    void SetupFailed(string message)
    {
        FailRunningLine();
        setupError = message;
        setupButton = H_SetupButton.Install;
        setupBusy = false;
        Publish();
    }

    void FailRunningLine()
    {
        for (var i = 0; i < setupLines.Length; i++)
            if (setupLines[i] == H_Line.Now) setupLines[i] = H_Line.Fail;
    }

    void Line(int i, H_Line state)
    {
        setupLines[i] = state;
        Publish();
    }

    async Task SetupTypedAsync(string text)
    {
        try
        {
            setupTarget = H_Endpoint.Parse(text);
        }
        catch (FormatException e)
        {
            setupError = e.Message;
            Publish();
            return;
        }
        await SetupCheckAsync();
    }

    async Task SetupCheckAsync()
    {
        if (setupTarget is not { } target || setupBusy) return;
        setupStep = H_SetupStep.Check;
        setupTitle = "Checking the robot";
        setupText = "";
        setupButton = null;
        setupError = null;
        setupNewPassword = false;
        setupNewVersion = null;
        setupBusy = true;
        Array.Clear(setupLines);
        Publish();

        // a session with this robot is reused: the app's own robot at home, or one signed in a step before (a new password)
        var client = robot != null && robot.Home == target && robot.Token != null && !robot.ViaRelay ? robot
            : setupClient != null && setupClient.Home == target && setupClient.Token != null ? setupClient
            : new H_RobotClient(target, null);
        setupClient = client;
        var route = await client.FindRouteAsync();
        if (client != setupClient) return; // the user started over, or went to another robot
        if (route == H_Route.NotOurs)
        {
            SetupStop("This robot doesn't run H Better Bot",
                "H Better Bot goes on a robot with the USB stick: make one on the USB stick page, then come back here for updates.", H_SetupButton.Usb);
            return;
        }
        if (route != H_Route.Home)
        {
            SetupStop("Can't reach the robot", $"Nothing answered at {H_Endpoint.Origin(target)}. Set up robot works only at home, on the robot's network.", H_SetupButton.Check);
            return;
        }
        if (client.Status!.NeedsPassword)
        {
            SetupChoosePassword();
            return;
        }
        if (options.RobotFiles == null)
        {
            await ReleaseAsync(now: true);
            if (client != setupClient) return;
            if (releaseProblem != null)
            {
                SetupStop("Couldn't look for an update", releaseProblem, H_SetupButton.Check);
                return;
            }
        }
        setupNewVersion = RobotBuildVersion;
        setupRelease = latest;
        if (setupNewVersion == null)
        {
            SetupStop("Nothing to install yet", H_Updater.Enabled ? "The newest release has no files for the robot."
                : "Robot downloads aren't set up in this build of the app yet.", H_SetupButton.Close);
            return;
        }

        var running = client.Status.Version;
        if (!H_Updater.IsNewer(setupNewVersion, running))
        {
            SetupStop("Your robot is up to date", $"It runs H Better Bot {running}, the newest version.", H_SetupButton.Close);
            return;
        }
        setupTitle = "An update is ready";
        setupText = $"Your robot runs H Better Bot {running}. This installs H Better Bot {setupNewVersion}.";
        setupButton = H_SetupButton.Continue;
        setupBusy = false;
        Publish();
    }

    /// <summary>The robot has no password yet: one is chosen here, at once, since until then anyone on the Wi-Fi could set it.</summary>
    void SetupChoosePassword()
    {
        setupStep = H_SetupStep.Signin;
        setupNewPassword = true;
        setupTitle = "Choose a password for the robot";
        setupText = "The robot has no password yet. Choose one now: until it's set, anyone on your Wi-Fi could set it.";
        setupBusy = false;
        Publish();
    }

    void SetupAskPassword()
    {
        setupStep = H_SetupStep.Signin;
        setupNewPassword = false;
        setupTitle = "Sign in";
        setupText = "The robot's password.";
        Publish();
    }

    async Task SetupSignInAsync(string password, string again, bool remember)
    {
        if (setupClient is not { } client || setupBusy) return;
        setupError = setupNewPassword ? NewPasswordProblem(password, again) : password.Length == 0 ? "Enter the robot's password." : null;
        if (setupError != null)
        {
            Publish();
            return;
        }
        setupBusy = true;
        Publish();
        var fresh = setupNewPassword;
        var (problem, taken) = fresh ? await client.SetupPasswordAsync(password) : (null, false);
        var result = fresh ? H_SignIn.Ok : await client.SignInAsync(password);
        if (client != setupClient) return;
        setupBusy = false;
        if (problem != null)
        {
            setupError = problem;
            // set from a phone or a browser meanwhile: that one is asked for
            if (taken) SetupAskPassword();
            else Publish();
            return;
        }
        switch (result)
        {
            case H_SignIn.Ok:
                setupPassword = password;
                setupRemember = remember;
                KeepPassword(client.Home, password, remember);
                if (fresh) await SetupCheckAsync();
                else SetupReadyToInstall();
                return;
            case H_SignIn.NoPassword: SetupChoosePassword(); return;
            case H_SignIn.WrongPassword: setupError = "Wrong password."; break;
            case H_SignIn.Wait: setupError = $"Too many tries. Wait {WaitText(client.WaitSeconds)}, then try again."; break;
            default: setupError = "Couldn't reach the robot. Check that it is on, then try again."; break;
        }
        Publish();
    }

    static string WaitText(int seconds)
    {
        var minutes = (seconds + 59) / 60;
        return seconds == 1 ? "1 second" : seconds < 60 ? $"{seconds} seconds" : minutes == 1 ? "1 minute" : $"{minutes} minutes";
    }

    /// <summary>Continue from Check: sign in first when the app has no session with this robot.</summary>
    void SetupContinue()
    {
        if (setupClient == null || setupButton != H_SetupButton.Continue) return;
        if (setupClient.Token == null) SetupAskPassword();
        else SetupReadyToInstall();
    }

    void SetupReadyToInstall()
    {
        setupStep = H_SetupStep.Install;
        setupTitle = $"Install H Better Bot {setupNewVersion}";
        setupText = "";
        setupButton = H_SetupButton.Install;
        Array.Clear(setupLines);
        Publish();
    }

    async Task SetupInstallAsync()
    {
        if (setupClient is not { } client || setupNewVersion is not { } version || setupButton != H_SetupButton.Install || setupInstalling) return;
        setupInstalling = setupBusy = true;
        setupError = null;
        setupButton = null;
        Array.Clear(setupLines);
        Publish();
        try
        {
            await InstallOnRobotAsync(client, version);
        }
        finally
        {
            setupInstalling = setupBusy = false;
        }
        Publish();
        // its restart ended the app's session too, and the bar shows the version it runs now
        if (setupLines[3] != H_Line.Wait && robot?.Home == client.Home) await ConnectAsync();
    }

    async Task InstallOnRobotAsync(H_RobotClient client, string version)
    {
        if (await WhyNotNowAsync(client) is { } why)
        {
            SetupFailed(why);
            return;
        }
        if (await GetAndCheckAsync(version) is not { } files) return;
        Line(2, H_Line.Now);
        try
        {
            await client.UploadBuildAsync(files.Bin, files.Web, files.Sums, files.Sig);
        }
        catch (H_RobotException e)
        {
            SetupFailed(e.Message);
            return;
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            SetupFailed("The files on this PC couldn't be read. Try again.");
            return;
        }
        Line(2, H_Line.Done);

        Line(3, H_Line.Now);
        var back = await WaitForRestartAsync(client.Home, version);
        if (back == null)
        {
            SetupStop("The robot hasn't come back yet",
                "The robot hasn't answered since it restarted. Leave it on its dock: it may need a few more minutes. Then check again.", H_SetupButton.Check);
            return;
        }
        Line(3, H_Line.Done);

        Line(4, H_Line.Now);
        if (back.Version != version)
        {
            SetupStop("The robot went back", "The new version did not start, so the robot went back to the one before. Nothing is broken.", H_SetupButton.Retry);
            return;
        }
        // the server answers before the robot's controller does: wait for it, so the first command after Done works
        for (var i = 0; i < 30 && !back.Ready; i++)
        {
            await Task.Delay(2000);
            back = await StatusAtAsync(client.Home) ?? back;
        }
        Line(4, H_Line.Done);
        setupStep = H_SetupStep.Done;
        setupTitle = "Done";
        setupText = $"Your robot now runs H Better Bot {version}." +
            (back.Ready ? "" : " It is still starting: give it a minute before you send it anywhere.");
        setupButton = H_SetupButton.Open;
    }

    /// <summary>Only a robot resting on its dock gets an update: a restart mid-clean would strand it. Null when it may.</summary>
    static async Task<string?> WhyNotNowAsync(H_RobotClient client)
    {
        try
        {
            var now = await client.StateAsync();
            return now.Docked && now.State is not ("cleaning" or "returning" or "paused") ? null
                : "Put the robot on its dock and wait until it rests there, then try again.";
        }
        catch (H_RobotException e)
        {
            return e.Message;
        }
    }

    /// <summary>The first two lines: the files on this PC, checked. Null when that failed, the page then says why.</summary>
    async Task<RobotFiles?> GetAndCheckAsync(string version)
    {
        Line(0, H_Line.Now);
        try
        {
            var files = await RobotFilesAsync(version);
            Line(0, H_Line.Done);
            Line(1, H_Line.Now);
            if (!IsRobotBinary(files.Bin)) throw new InvalidDataException("Not a program for the robot.");
            Line(1, H_Line.Done);
            return files;
        }
        catch (InvalidDataException)
        {
            SetupStop("The download didn't pass the check", "The download did not pass our check and was not sent to the robot.", H_SetupButton.Retry);
        }
        catch (Exception e) when (e is HttpRequestException or TaskCanceledException)
        {
            SetupFailed("The download stopped. Check the internet connection and try again.");
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            SetupFailed("The download couldn't be saved. Check that this PC has free space, then try again.");
        }
        return null;
    }

    /// <summary>
    /// Waits for the robot to come back after the upload. An answer from the old build only counts once the robot was
    /// seen away (or after a minute), because the old one keeps answering for a moment before it restarts.
    /// </summary>
    static async Task<H_RobotStatus?> WaitForRestartAsync(Uri target, string expected)
    {
        var start = DateTimeOffset.Now;
        var sawAway = false;
        H_RobotStatus? last = null;
        await Task.Delay(4000);
        while (DateTimeOffset.Now - start < TimeSpan.FromMinutes(3))
        {
            if (await StatusAtAsync(target) is { } now)
            {
                last = now;
                if (last.Version == expected || sawAway || DateTimeOffset.Now - start > TimeSpan.FromMinutes(1)) return last;
            }
            else
            {
                sawAway = true;
            }
            await Task.Delay(2000);
        }
        return last;
    }

    static async Task<H_RobotStatus?> StatusAtAsync(Uri target)
    {
        var probe = new H_RobotClient(target, null);
        return await probe.FindRouteAsync() == H_Route.Home ? probe.Status : null;
    }

    /// <summary>A 64-bit ARM Linux program, which is what the robot runs; anything else is never sent.</summary>
    static bool IsRobotBinary(string path)
    {
        var head = new byte[20];
        using var f = File.OpenRead(path);
        if (f.Read(head, 0, head.Length) < head.Length) return false;
        return head[0] == 0x7F && head[1] == (byte)'E' && head[2] == (byte)'L' && head[3] == (byte)'F' && head[4] == 2 &&
               BitConverter.ToUInt16(head, 18) == 183;
    }

    /// <summary>The version of a --robot-files build (development); null when the folder has no robot program.</summary>
    static string? RobotFilesVersion(string folder)
    {
        var bin = Directory.GetFiles(folder).FirstOrDefault(f => !f.EndsWith(".tar.gz") && f.Contains("linux-arm64"));
        if (bin == null) return null;
        var m = Regex.Match(Path.GetFileName(bin), @"H_BetterBotRobot-(.+)-linux-arm64$");
        return m.Success ? m.Groups[1].Value : "0.0.0";
    }

    /// <summary>The robot's program and page on this PC, and the release's signed list as it was published.</summary>
    sealed record RobotFiles(string Bin, string? Web, byte[]? Sums, byte[]? Sig);

    /// <summary>
    /// The robot's two files of the release, checked against the signed checksums, and the signed list itself: the
    /// robot installs only files its signature covers. A --robot-files folder sends its SHA256SUMS + .sig when it has them.
    /// </summary>
    async Task<RobotFiles> RobotFilesAsync(string version)
    {
        if (options.RobotFiles is { } folder)
        {
            var files = Directory.GetFiles(folder);
            byte[]? Read(string name) => File.Exists(Path.Combine(folder, name)) ? File.ReadAllBytes(Path.Combine(folder, name)) : null;
            return new RobotFiles(files.First(f => !f.EndsWith(".tar.gz") && f.Contains("linux-arm64")), files.FirstOrDefault(f => f.EndsWith(".tar.gz")),
                Read("SHA256SUMS"), Read("SHA256SUMS.sig"));
        }
        var release = setupRelease ?? throw new InvalidDataException("No release to take the files from.");
        var signed = await H_Updater.SignedSumsAsync(release);
        var bin = await H_Updater.DownloadAsync(release, H_Updater.RobotAsset(version), signed.Map);
        var webName = H_Updater.RobotWebAsset(version);
        var web = release.Assets.ContainsKey(webName) ? await H_Updater.DownloadAsync(release, webName, signed.Map) : null;
        return new RobotFiles(bin, web, signed.Text, signed.Signature);
    }

    async Task SetupOpenRobotAsync()
    {
        if (setupClient is { } client && !setupInstalling) await OpenSetUpRobotAsync(client, setupPassword, setupRemember);
    }

    /// <summary>Opens the robot of Set up robot or of the USB install as this PC's robot, signed in with the password typed there.</summary>
    async Task OpenSetUpRobotAsync(H_RobotClient client, string? password, bool remember)
    {
        ForgetSetup();
        if (settings.RobotAddress == H_Endpoint.Origin(client.Home))
        {
            // the user just signed in to it by hand: it is this PC's robot, even with a new id
            if (client.Token != null) SetPinnedId(client.PinnedId);
            robotOpensByItself = true;
            await ConnectAsync();
        }
        else
        {
            await UseRobotAsync(client.Home, "", null);
        }
        if (password != null && page == H_Page.Password && robot?.Home == client.Home) await SignInAsync(password, remember);
    }

    object SetupSnapshot() => new
    {
        step = setupStep,
        lastStep = setupStoppedAt,
        title = setupTitle,
        text = setupText,
        button = setupButton,
        error = setupError,
        busy = setupBusy,
        newPassword = setupNewPassword,
        target = setupTarget != null ? H_Endpoint.Origin(setupTarget) : null,
        homeOnly = robot != null && robot.ViaRelay && setupTarget == null,
        updates = setupStep != H_SetupStep.Find && setupNewVersion != null,
        robots = FoundRows(),
        searching,
        lines = SetupLineTexts.Select((t, i) => new
        {
            text = i == 0 && options.RobotFiles != null ? "Read the files" : t,
            state = setupLines[i],
        }),
    };
}
