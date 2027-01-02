using System.Net;
using System.Runtime.InteropServices;
using System.Text.Json;
using System.Text.Json.Serialization;

namespace H_BetterBot;

/// <summary>What the window shows. Robot is the robot's own page, the others are the app's (the names are the ones app.js knows).</summary>
public enum H_Page { Robot, Find, Password, Unreachable, Phones, Setup, Usb, Updates }

/// <summary>
/// The app itself: the robot connection, the tray icon, the window and its pages. Everything runs on the UI thread
/// (awaits come back to it), so no locking. The pages are drawn by wwwroot/app.js from one state object that is sent
/// again after every change; the pages answer with small commands (OnPageMessage).
/// </summary>
public sealed partial class H_App : ApplicationContext
{
    const string DefaultTitle = "SwitchBot S20";

    readonly H_Options options;
    readonly H_AppSettings settings = H_AppSettings.Load();
    readonly H_MainForm form;
    readonly SynchronizationContext ui;
    readonly RegisteredWaitHandle showWait;
    readonly System.Windows.Forms.Timer poll = new() { Interval = 5000 };
    readonly System.Windows.Forms.Timer retry = new() { Interval = 5000 };
    readonly System.Windows.Forms.Timer hourly = new() { Interval = 60 * 60 * 1000 };
    static readonly JsonSerializerOptions PageJson = new(JsonSerializerDefaults.Web) { Converters = { new JsonStringEnumConverter(JsonNamingPolicy.CamelCase) } };

    H_RobotClient? robot;
    H_RobotState? state;
    bool reachable;
    int misses;
    H_Route lost = H_Route.NoAnswer;  // why it can't be reached
    Task? connecting;
    H_RobotClient? connectingTo;

    H_Page page = H_Page.Find;
    // the robot's page opens by itself once the robot answers: at the start and after the user picked a robot, until
    // the user goes somewhere else
    bool robotOpensByItself = true;
    bool webViewsStarting;
    DateTime pageFailedAt;
    readonly Queue<DateTime> pageSignedOutAt = [];

    // find
    bool searching;
    double searchProgress;
    bool searched;
    DateTime searchedAt;
    List<H_FoundRobot> found = [];
    string? findError;
    H_ConnectLink? confirm;

    // sign in
    string? passwordError;
    bool signingIn;

    public H_App(H_Options options, EventWaitHandle show)
    {
        this.options = options;
        form = new H_MainForm(this, settings, options.DevTools);
        ui = SynchronizationContext.Current ?? new WindowsFormsSynchronizationContext();
        tray = CreateTray();
        showWait = ThreadPool.RegisterWaitForSingleObject(show, (_, _) => ui.Post(s => OpenWindow(), null), null, -1, false);

        poll.Tick += async (_, _) => await OncePerTickAsync(poll, PollAsync);
        retry.Tick += async (_, _) =>
        {
            retry.Interval = form.Visible ? 5000 : 15000;
            await OncePerTickAsync(retry, ConnectAsync);
            if (robot == null || reachable) retry.Stop();
        };
        hourly.Tick += async (_, _) => await CheckForUpdatesAsync(byHand: false);
        hourly.Start();

        if (!options.Tray) OpenWindow();
        StartUp();
    }

    async void StartUp()
    {
        if (options.Updated) ShowUpdatedNote();
        await ConnectAsync();
        // a moment after the start, so the first look at the robot isn't slowed down
        await Task.Delay(TimeSpan.FromSeconds(10));
        await CheckForUpdatesAsync(byHand: false);
    }

    /// <summary>The timer waits while [work] runs, so a slow network doesn't pile up requests.</summary>
    async Task OncePerTickAsync(System.Windows.Forms.Timer timer, Func<Task> work)
    {
        timer.Stop();
        try { await work(); }
        finally
        {
            if (!form.Quitting) timer.Start();
        }
    }

    // ---------------------------------------------------------------- the window

    public async void OpenWindow()
    {
        form.BringForward();
        if (!form.WebViewsReady && !await StartWebViewsAsync()) return;
        // the window may have sat in the tray for hours: an old list could still show a robot from before its install
        if (!searching && SearchIsStale && (page == H_Page.Find || (page == H_Page.Setup && setupStep == H_SetupStep.Find))) _ = SearchAsync();
        ApplyPage();
    }

    /// <summary>False when the window can't show pages: without WebView2 the app quits, a failed start can be tried again.</summary>
    async Task<bool> StartWebViewsAsync()
    {
        if (webViewsStarting) return false; // who started them shows the page
        webViewsStarting = true;
        try
        {
            while (true)
            {
                try
                {
                    if (await form.StartWebViewsAsync()) break;
                    AskForWebView2();
                    return false;
                }
                catch (Exception e)
                {
                    // whatever it was, the window would stay black without a word
                    H_Program.WriteErrorLog(e);
                    if (form.Quitting || !AskToTryAgain()) return false;
                    form.RenewWebViews();
                }
            }
        }
        finally
        {
            webViewsStarting = false;
        }
        // the robot's page may still hold a session from before that the app can use
        if (page == H_Page.Password && robot is { } client && await AdoptPageSessionAsync(client)) FollowRobot();
        return true;
    }

    bool AskToTryAgain()
    {
        var again = new TaskDialogButton("Try again");
        var quit = new TaskDialogButton("Quit");
        var answer = TaskDialog.ShowDialog(form, new TaskDialogPage
        {
            Caption = "H Better Bot",
            Heading = "The window couldn't start",
            Text = "Microsoft's WebView2, which shows the robot's page, didn't start. If it happens again, restart the PC.",
            Buttons = { again, quit },
            Icon = TaskDialogIcon.Warning,
        });
        if (answer == again) return true;
        Quit();
        return false;
    }

    /// <summary>The browser process behind the web views ended: new ones, at once or when the window opens again.</summary>
    public void WebViewsGone()
    {
        if (!form.WebViewsReady || form.Quitting) return; // both views say so
        StopMicrophone();
        form.RenewWebViews();
        if (form.Visible) OpenWindow();
    }

    /// <summary>Microsoft's WebView2 isn't on this PC (rare on Windows 11, possible on old Windows 10).</summary>
    void AskForWebView2()
    {
        var get = new TaskDialogButton("Get it");
        var quit = new TaskDialogButton("Quit");
        var answer = TaskDialog.ShowDialog(form, new TaskDialogPage
        {
            Caption = "H Better Bot",
            Heading = "One more piece is needed",
            Text = "H Better Bot shows the robot's page with Microsoft's WebView2. It is a small download from Microsoft.",
            Buttons = { get, quit },
            Icon = TaskDialogIcon.Information,
        });
        if (answer == get) H_Window.OpenOutside("https://go.microsoft.com/fwlink/p/?LinkId=2124703");
        Quit();
    }

    public void WindowHidden()
    {
        StopMicrophone();
        form.SaveBounds(settings);
        if (!settings.ToldAboutTray)
        {
            settings.ToldAboutTray = true;
            Announce("H Better Bot is still running, next to the clock. Right-click its icon to quit.");
        }
        settings.Save();
        poll.Interval = 15000;
    }

    /// <summary>The user goes to a page. In the robot's place stands what is missing for it, when something is.</summary>
    public void ShowPage(H_Page wanted)
    {
        robotOpensByItself = false;
        SwitchTo(wanted == H_Page.Robot ? RobotPlace : wanted);
    }

    /// <summary>The robot's page, or the page that is in its way.</summary>
    H_Page RobotPlace => settings.RobotAddress == null ? H_Page.Find
        : robot == null || !reachable ? H_Page.Unreachable
        : robot.Token == null && !robot.Status!.NeedsPassword ? H_Page.Password
        : H_Page.Robot; // a robot without a password asks for one on its own page

    /// <summary>
    /// Something changed about the robot. The window follows only where the robot's place is on screen, or when the user
    /// waits for it; any other page stays.
    /// </summary>
    void FollowRobot()
    {
        if (!robotOpensByItself && page is not (H_Page.Robot or H_Page.Password or H_Page.Unreachable)) return;
        robotOpensByItself = false;
        SwitchTo(RobotPlace);
    }

    void SwitchTo(H_Page next)
    {
        if (next == H_Page.Setup && page != H_Page.Setup) StartSetup();
        if (next == H_Page.Phones && page != H_Page.Phones) OpenPhones();
        if (next == H_Page.Usb && page != H_Page.Usb) OpenUsb();
        if (next == H_Page.Find && !searching && (page != H_Page.Find ? SearchIsStale : !searched)) _ = SearchAsync();
        var wasSetup = page == H_Page.Setup;
        page = next;
        if (page != H_Page.Robot) StopMicrophone();
        if (wasSetup != (page == H_Page.Setup)) RefreshUpdateStrip();
        ApplyPage();
    }

    void ApplyPage()
    {
        if (!form.WebViewsReady) return;
        if (page == H_Page.Robot && robot != null) form.ShowRobot(robot);
        else form.ShowAppPage(page);
        Publish();
    }

    /// <summary>The robot's page failed to load (the robot went away, or the route changed under it).</summary>
    public async void RobotPageFailed()
    {
        if (page != H_Page.Robot) return;
        var again = DateTime.UtcNow - pageFailedAt < TimeSpan.FromSeconds(10);
        pageFailedAt = DateTime.UtcNow;
        // the robot answers but its page doesn't load: not in a circle, the retry timer goes on
        if (again) Unreachable(H_Route.NoAnswer);
        else await ConnectAsync();
    }

    /// <summary>
    /// The robot refused the page's session, as it does after every restart. The app signs in again and loads the page with
    /// the new one. When that doesn't help twice in a row, the robot's own sign-in stays.
    /// </summary>
    public async void RobotPageSignedOut()
    {
        if (page != H_Page.Robot || robot?.Token == null) return;
        while (pageSignedOutAt.Count > 0 && DateTime.UtcNow - pageSignedOutAt.Peek() > TimeSpan.FromSeconds(30)) pageSignedOutAt.Dequeue();
        if (pageSignedOutAt.Count >= 2) return;
        pageSignedOutAt.Enqueue(DateTime.UtcNow);
        form.CoverRobot();
        await ConnectAsync();
    }

    public void OpenInBrowser()
    {
        if (robot == null) return;
        if (robot.ViaRelay)
        {
            // the relay's own connect address keeps its key in that browser's cookie, then opens the robot
            H_Window.OpenOutside(new Uri(robot.Relay!.Base, "connect?key=" + robot.Relay.Key).AbsoluteUri, chrome: true);
            return;
        }
        H_Window.OpenOutside((robot.Base ?? robot.Home).AbsoluteUri, chrome: true);
    }

    /// <summary>Where the robot camera's pictures (or videos) go: the folder the user picked, else Pictures / Videos \ H Better Bot.</summary>
    public string CaptureFolder(bool picture) =>
        (picture ? settings.PicturesFolder : settings.VideosFolder) is { Length: > 0 } picked ? picked
            : Path.Combine(Environment.GetFolderPath(picture ? Environment.SpecialFolder.MyPictures : Environment.SpecialFolder.MyVideos), "H Better Bot");

    public bool CaptureFolderPicked => !string.IsNullOrEmpty(settings.PicturesFolder) || !string.IsNullOrEmpty(settings.VideosFolder);

    public void CaptureSaved(string path, bool picture) =>
        Announce($"{(picture ? "Picture" : "Video")} saved to {Path.GetDirectoryName(path)}.", () => H_Window.ShowInExplorer(path));

    public void CaptureFailed(bool picture) =>
        Announce($"The {(picture ? "picture" : "video")} couldn't be saved to {CaptureFolder(picture)}.");

    public void PickCaptureFolder(bool picture)
    {
        using var dialog = new FolderBrowserDialog
        {
            Description = picture ? "Where pictures from the robot's camera go" : "Where videos from the robot's camera go",
            UseDescriptionForTitle = true,
            InitialDirectory = CaptureFolder(picture),
            ShowNewFolderButton = true,
        };
        if (dialog.ShowDialog(form) != DialogResult.OK) return;
        if (picture) settings.PicturesFolder = dialog.SelectedPath;
        else settings.VideosFolder = dialog.SelectedPath;
        settings.Save();
    }

    public void DefaultCaptureFolders()
    {
        settings.PicturesFolder = null;
        settings.VideosFolder = null;
        settings.Save();
    }

    public void FindAnotherRobot()
    {
        searched = false;
        confirm = null;
        findError = null;
        OpenWindow();
        ShowPage(H_Page.Find);
    }

    public void Quit()
    {
        form.SaveBounds(settings);
        settings.Save();
        form.Quitting = true;
        foreach (var timer in new[] { poll, retry, hourly, usbTimer, phonesTimer }) timer.Stop();
        phoneTools?.StopServer();
        tray.Visible = false;
        form.Close();
        ExitThread();
    }

    protected override void Dispose(bool disposing)
    {
        if (disposing)
        {
            showWait.Unregister(null);
            poll.Dispose();
            retry.Dispose();
            hourly.Dispose();
            phonesTimer.Dispose();
            usbTimer.Dispose();
            tray.Dispose();
            trayIcon?.Dispose();
            form.Dispose();
        }
        base.Dispose(disposing);
    }

    // ---------------------------------------------------------------- the robot

    string Title => string.IsNullOrWhiteSpace(settings.RobotName) ? DefaultTitle : settings.RobotName!;

    /// <summary>
    /// Looks for the saved robot (home first, then its relay) and signs in without asking where it can. A second call
    /// while one runs waits for that one.
    /// </summary>
    Task ConnectAsync()
    {
        if (settings.RobotAddress == null)
        {
            robot = null;
            FollowRobot();
            RefreshChrome();
            return Task.CompletedTask;
        }
        robot = SavedRobot(settings.RobotAddress);
        if (connecting is { IsCompleted: false } && connectingTo == robot) return connecting;
        connectingTo = robot;
        return connecting = ConnectToAsync(robot);
    }

    /// <summary>The robot from the settings; the one there is stays, with its session, when nothing about it changed.</summary>
    H_RobotClient SavedRobot(string address)
    {
        var home = H_Endpoint.Parse(address);
        H_Relay? relay = null;
        if (settings.RelayAddress is { } ra && Uri.TryCreate(ra, UriKind.Absolute, out var relayBase) &&
            H_Credentials.Load(H_Credentials.RelayKeyTarget(relayBase)) is { } key)
            relay = new H_Relay(relayBase, key);
        return robot != null && robot.Home == home && robot.Relay == relay ? robot
            : new H_RobotClient(home, relay) { PinnedId = settings.RobotId, Pinned = SetPinnedId };
    }

    async Task ConnectToAsync(H_RobotClient client)
    {
        var route = await client.FindRouteAsync();
        if (client != robot) return; // another robot was picked meanwhile
        if (route is not (H_Route.Home or H_Route.Relay))
        {
            Unreachable(route);
            return;
        }
        reachable = true;
        misses = 0;
        retry.Stop();
        poll.Start();

        // a robot with no password yet gets one on its own page; the app picks that session up afterwards
        if (!client.Status!.NeedsPassword)
        {
            var gone = await SignInQuietlyAsync(client);
            if (client != robot) return;
            if (gone is { } why)
            {
                Unreachable(why);
                return;
            }
        }
        FollowRobot();
        RefreshChrome();
        if (client.Token != null && state == null) await ReadStateAsync(client);
    }

    /// <summary>
    /// Signs in with what is there: the session the app has, the saved password, or the session of the robot's own page.
    /// Returns how the robot got lost meanwhile, null when it still answers (without a token: the password has to be typed).
    /// </summary>
    async Task<H_Route?> SignInQuietlyAsync(H_RobotClient client)
    {
        if (client.Token != null)
        {
            // asked before the page is shown: a robot that restarted has forgotten the session, and the client then
            // signs in again with the password it still has
            var refused = await ReadStateAsync(client);
            if (client.Token != null)
            {
                // any answer will do, "still starting" too
                if (refused == null || refused.Status != null) return null;
                return refused.Message == H_RobotClient.OtherRobotText ? H_Route.OtherRobot : H_Route.NoAnswer;
            }
        }
        var target = H_Credentials.PasswordTarget(client.Home);
        if (H_Credentials.Load(target) is { } saved)
        {
            switch (await client.SignInAsync(saved))
            {
                case H_SignIn.Ok:
                    if (client == robot) passwordError = null;
                    return null;
                case H_SignIn.WrongPassword:
                    H_Credentials.Forget(target);
                    if (client == robot) passwordError = "The saved password didn't work. Type the robot's password again.";
                    break;
                case H_SignIn.NoAnswer: return H_Route.NoAnswer;
                case H_SignIn.OtherRobot: return H_Route.OtherRobot;
            }
        }
        await AdoptPageSessionAsync(client);
        return null;
    }

    /// <summary>Uses the session of the robot's page when the user signed in there.</summary>
    async Task<bool> AdoptPageSessionAsync(H_RobotClient client)
    {
        if (client.Base == null || await form.PageTokenAsync(client.Base) is not { } token || client != robot) return false;
        if (!await client.AdoptTokenAsync(token) || client != robot) return false;
        form.PageHolds(token);
        passwordError = null;
        return true;
    }

    /// <summary>Reads the robot's state for the tray and the bar. Returns why it didn't come, null when it did.</summary>
    async Task<H_RobotException?> ReadStateAsync(H_RobotClient client)
    {
        try
        {
            var now = await client.StateAsync();
            if (client != robot) return null;
            state = now;
            misses = 0;
            RefreshChrome();
            return null;
        }
        catch (H_RobotException e)
        {
            return e;
        }
    }

    void Unreachable(H_Route why)
    {
        reachable = false;
        state = null;
        lost = why;
        // a hidden page would go on asking the stranger's robot with the cookie
        if (why == H_Route.OtherRobot) form.ClearRobotSession();
        FollowRobot();
        RefreshChrome();
        retry.Start();
    }

    string UnreachableText()
    {
        var at = robot == null ? "" : H_Endpoint.Origin(robot.Home);
        return lost switch
        {
            H_Route.RelayRefused => H_RobotClient.RelayRefused,
            H_Route.RelayNoRobot => H_RobotClient.RelayNoRobot,
            H_Route.OtherRobot => H_RobotClient.OtherRobotHelp,
            H_Route.NotOurs => $"Something answers at {at}, but it isn't a robot running H Better Bot. Is that the robot's address?",
            _ => $"Nothing answered at {at}. Is this PC on the home network, and is the robot switched on? If your router gave it a new address, choose Find robot.",
        };
    }

    /// <summary>Keeps up with the robot: its state, a session that ended, the way to it. Two misses in a row look for it again.</summary>
    async Task PollAsync()
    {
        poll.Interval = form.Visible ? 5000 : 15000;
        if (robot is not { } client || !reachable) return;
        if (client.Token == null)
        {
            // signed in, or the first password set, on the robot's own page
            if (page == H_Page.Robot && await AdoptPageSessionAsync(client)) await ReadStateAsync(client);
            RefreshChrome();
            return;
        }
        if (client.MayBeHomeAgain && !await FindAgainAsync(client)) return;

        var refused = await ReadStateAsync(client);
        if (client != robot) return;
        if (refused?.Status == HttpStatusCode.Unauthorized)
        {
            state = null;
            await ConnectAsync();
            return;
        }
        // a stranger's robot at home is said at once (the relay takes over when there is one), no second miss
        if (refused != null && (refused.Message == H_RobotClient.OtherRobotText || ++misses >= 2) && !await FindAgainAsync(client)) return;
        // the session or the way to the robot may be a new one: the page follows
        if (page == H_Page.Robot && form.WebViewsReady) form.ShowRobot(client);
        if (refused != null) RefreshChrome();
    }

    /// <summary>Looks for the way to the robot again; false when there is none, or another robot was picked meanwhile.</summary>
    async Task<bool> FindAgainAsync(H_RobotClient client)
    {
        var route = await client.FindRouteAsync();
        if (client != robot) return false;
        misses = 0;
        if (route is H_Route.Home or H_Route.Relay) return true;
        Unreachable(route);
        return false;
    }

    /// <summary>Signs in with the password typed on the app's page.</summary>
    async Task SignInAsync(string password, bool remember)
    {
        if (robot is not { } client || signingIn) return;
        if (password.Length == 0)
        {
            passwordError = "Enter the robot's password.";
            Publish();
            return;
        }
        signingIn = true;
        passwordError = null;
        Publish();
        var result = await client.SignInAsync(password);
        signingIn = false;
        // another robot was picked meanwhile: this password isn't for that one
        if (client == robot)
        {
            switch (result)
            {
                case H_SignIn.Ok:
                    KeepPassword(client.Home, password, remember);
                    FollowRobot();
                    await PollAsync();
                    return;
                case H_SignIn.NoPassword:
                    FollowRobot();
                    return;
                case H_SignIn.OtherRobot:
                    Unreachable(H_Route.OtherRobot);
                    return;
                case H_SignIn.WrongPassword:
                    passwordError = "Wrong password.";
                    break;
                case H_SignIn.NoAnswer:
                    passwordError = "Couldn't reach the robot. Check that it is on, then try again.";
                    break;
            }
        }
        Publish();
    }

    /// <summary>A password the robot just took: kept for the next start, or forgotten when it shouldn't be.</summary>
    void KeepPassword(Uri home, string password, bool remember)
    {
        var target = H_Credentials.PasswordTarget(home);
        if (!remember) H_Credentials.Forget(target);
        else if (!H_Credentials.Save(target, password)) Announce("Windows didn't save the robot's password. You'll have to type it again at the next start.");
    }

    /// <summary>Null when the robot can take it as its new password, else what to change.</summary>
    static string? NewPasswordProblem(string password, string again) =>
        password.Length < 8 ? "Use at least 8 characters." : password != again ? "The two passwords aren't the same." : null;

    /// <summary>
    /// Signs this PC out: the saved password, the app's session and the one of the robot's page go. The robot can't end a
    /// session, so nothing may keep one here.
    /// </summary>
    public void SignOut()
    {
        if (robot == null) return;
        H_Credentials.Forget(H_Credentials.PasswordTarget(robot.Home));
        robot = robot.SignedOut();
        state = null;
        passwordError = null;
        usbPassword = null;
        setupPassword = null;
        ForgetSetup();
        form.ClearRobotSession();
        ShowPage(H_Page.Robot);
        RefreshChrome();
    }

    /// <summary>The robot this PC signed in to (null = none known): kept in the settings and handed to the client's check.</summary>
    void SetPinnedId(string? id)
    {
        settings.RobotId = id;
        settings.Save();
        if (robot != null) robot.PinnedId = id;
    }

    /// <summary>
    /// "Sign in again" when a different robot answers at home (the user's robot was reset or replaced): the old id, the
    /// saved password and the session go, nothing is sent; the robot that accepts the password typed next is pinned.
    /// </summary>
    async Task TrustTheRobotHereAsync()
    {
        SetPinnedId(null);
        if (settings.RobotAddress != null) H_Credentials.Forget(H_Credentials.PasswordTarget(H_Endpoint.Parse(settings.RobotAddress)));
        robot = null;
        passwordError = null;
        form.ClearRobotSession();
        await ConnectAsync();
    }

    /// <summary>Makes [home] the app's robot and opens it. A different robot or relay drops the old sign-in.</summary>
    async Task UseRobotAsync(Uri home, string name, H_Relay? relay)
    {
        var oldHome = settings.RobotAddress;
        var oldRelay = settings.RelayAddress;
        var sameRobot = oldHome == H_Endpoint.Origin(home);
        var sameRelay = oldRelay == relay?.Base.AbsoluteUri;
        // picked again at the same address, but it shows another id (reset or replaced): a new robot, signed in by hand
        if (sameRobot && settings.RobotId != null)
        {
            var probe = new H_RobotClient(home, null);
            if (await probe.FindRouteAsync() == H_Route.Home && probe.Status?.RobotId != settings.RobotId) sameRobot = false;
        }
        if (!sameRobot || !sameRelay)
        {
            SetPinnedId(null);
            if (oldHome != null) H_Credentials.Forget(H_Credentials.PasswordTarget(H_Endpoint.Parse(oldHome)));
            if (oldRelay != null && Uri.TryCreate(oldRelay, UriKind.Absolute, out var r)) H_Credentials.Forget(H_Credentials.RelayKeyTarget(r));
            form.ClearRobotSession();
            robot = null;
            state = null;
            reachable = false;
        }
        if (relay != null && !H_Credentials.Save(H_Credentials.RelayKeyTarget(relay.Base), relay.Key))
            Announce("Windows didn't save the relay's key, so the robot can't be reached away from home.");
        settings.RobotAddress = H_Endpoint.Origin(home);
        settings.RobotName = name.Length > 0 ? name : settings.RobotName is { Length: > 0 } && sameRobot ? settings.RobotName : null;
        settings.RelayAddress = relay?.Base.AbsoluteUri;
        settings.Save();
        confirm = null;
        passwordError = null;
        ForgetSetup();
        robotOpensByItself = true;
        await ConnectAsync();
    }

    // ---------------------------------------------------------------- find

    /// <summary>No search yet, or the last one is over 30 s old (a robot may have been set up or switched off since).</summary>
    bool SearchIsStale => !searched || DateTime.UtcNow - searchedAt > TimeSpan.FromSeconds(30);

    async Task SearchAsync()
    {
        if (searching) return;
        searching = true;
        searchProgress = 0;
        findError = null;
        Publish();
        try
        {
            found = await FindRobotsAsync(new H_PageProgress(p =>
            {
                searchProgress = p;
                Publish();
            }));
        }
        finally
        {
            searching = false;
        }
        searched = true;
        searchedAt = DateTime.UtcNow;
        searchProgress = 1;
        Publish();
    }

    /// <summary>The robots on the network; with --robot only that one, never a sweep of the real network.</summary>
    async Task<List<H_FoundRobot>> FindRobotsAsync(IProgress<double>? progress = null)
    {
        if (options.Robot == null) return await H_RobotFinder.ScanAsync(progress);
        return await H_RobotFinder.ProbeAsync(H_Endpoint.Parse(options.Robot)) is { } one ? [one] : [];
    }

    async Task OpenFoundAsync(string address)
    {
        var r = found.FirstOrDefault(f => f.Address == address);
        if (r == null) return;
        // its name and its relay stay; at a new address its password is typed once more
        var own = IsOurs(r);
        await UseRobotAsync(H_Endpoint.Parse(r.Address), own ? settings.RobotName ?? "" : "", own ? robot?.Relay : null);
    }

    /// <summary>This PC's own robot, known by its id, maybe at a new address.</summary>
    bool IsOurs(H_FoundRobot f) => f.Id != null && f.Id == settings.RobotId;

    async Task TypedAsync(string text)
    {
        Uri home;
        try { home = H_Endpoint.Parse(text); }
        catch (FormatException e)
        {
            findError = e.Message;
            Publish();
            return;
        }
        findError = null;
        searching = true;
        Publish();
        var r = await H_RobotFinder.ProbeAsync(home);
        searching = false;
        if (r == null)
        {
            // something can answer there that isn't H Better Bot: say so rather than "nothing"
            var notOurs = await new H_RobotClient(home, null).FindRouteAsync() == H_Route.NotOurs;
            findError = notOurs
                ? $"Something answers at {H_Endpoint.Origin(home)}, but it isn't a robot running H Better Bot. H Better Bot goes on a robot with the USB stick."
                : $"Nothing answered at {H_Endpoint.Origin(home)}. Check the address, and that the robot is on.";
            Publish();
            return;
        }
        if (!found.Any(f => f.Address == r.Address)) found.Add(r);
        await OpenFoundAsync(r.Address);
    }

    void PasteLink()
    {
        string text;
        try { text = Clipboard.ContainsText() ? Clipboard.GetText() : ""; }
        catch (ExternalException)
        {
            findError = "Another program is using the clipboard right now. Try again.";
            Publish();
            return;
        }
        try
        {
            confirm = H_ConnectLink.Parse(text, testRelay: options.Robot != null);
            findError = null;
        }
        catch (FormatException e)
        {
            confirm = null;
            findError = text.Trim().Length == 0 ? "Copy the connect link on the robot's System page first, then paste it here." : e.Message;
        }
        Publish();
    }

    // ---------------------------------------------------------------- the page bridge

    /// <summary>A command from the app's own pages (never from the robot's page, see H_MainForm).</summary>
    public async void OnPageMessage(string json)
    {
        JsonElement m;
        try { m = JsonDocument.Parse(json).RootElement.Clone(); }
        catch (JsonException) { return; }
        string S(string name) => m.TryGetProperty(name, out var v) && v.ValueKind == JsonValueKind.String ? v.GetString() ?? "" : "";
        bool B(string name) => m.TryGetProperty(name, out var v) && v.ValueKind == JsonValueKind.True;

        switch (S("cmd"))
        {
            case "ready": Publish(); break;
            case "back": ShowPage(H_Page.Robot); break;
            case "page": ShowPage(Enum.TryParse<H_Page>(S("name"), ignoreCase: true, out var to) ? to : H_Page.Robot); break;

            case "find.start": searched = false; await SearchAsync(); break;
            case "find.open": await OpenFoundAsync(S("address")); break;
            case "find.typed": await TypedAsync(S("text")); break;
            case "find.paste": PasteLink(); break;
            case "find.confirm":
                if (confirm is { } c) await UseRobotAsync(c.Home, c.Name, c.Relay);
                break;
            case "find.cancel": confirm = null; findError = null; Publish(); break;

            case "password.submit": await SignInAsync(S("password"), B("remember")); break;
            case "unreachable.retry": await ConnectAsync(); break;
            case "unreachable.repair": await TrustTheRobotHereAsync(); break;

            case "phones.tools": await DownloadPhoneToolsAsync(); break;
            case "phones.install": await InstallOnPhoneAsync(S("id")); break;
            case "phones.forget": await ForgetPhoneAsync(S("id")); break;
            case "phones.forgotten": await ShowForgottenPhonesAsync(asked: true); break;
            case "phones.addOpen": AddPhoneOpened(); break;
            case "phones.all": await UpdateAllPhonesAsync(); break;
            case "phones.pair": await PairPhoneAsync(S("address"), S("code")); break;
            case "phones.connect": await ConnectPhoneAsync(S("address")); break;
            case "phones.code": ShowConnectCode(); break;

            case "setup.check": await SetupCheckAsync(); break;
            case "setup.typed": await SetupTypedAsync(S("text")); break;
            case "setup.pick": await SetupTypedAsync(S("address")); break;
            case "setup.signin": await SetupSignInAsync(S("password"), S("again"), B("remember")); break;
            case "setup.continue": SetupContinue(); break;
            case "setup.install": await SetupInstallAsync(); break;
            case "setup.other": SetupOtherRobot(); break;
            case "setup.open": await SetupOpenRobotAsync(); break;
            case "setup.phone": ShowPage(H_Page.Phones); break;

            case "usb.accept": UsbAccept(B("accepted")); break;
            case "usb.go": UsbGo(Enum.TryParse<H_UsbStep>(S("to"), ignoreCase: true, out var step) ? step : usbStep); break;
            case "usb.pick": PickStick(S("id")); break;
            case "usb.open": OpenStick(S("id")); break;
            case "usb.prepare": await PrepareStickAsync(S("id"), B("backedUp")); break;
            case "usb.copy": await CopyToStickAsync(S("id")); break;
            case "usb.eject": await EjectStickAsync(); break;
            case "usb.manual": UsbManual(B("on")); break;
            case "usb.typed": await UsbTypedAsync(S("text")); break;
            case "usb.password": await UsbSetPasswordAsync(S("password"), S("again"), B("remember")); break;
            case "usb.open-robot": await UsbOpenRobotAsync(); break;
            case "usb.restart": UsbRestart(); break;

            case "updates.check": await CheckForUpdatesAsync(byHand: true); break;
            case "updates.install": InstallAppUpdate(); break;
            case "updates.skip": SkipUpdate(); break;
            case "updates.robot": AskAwayUpdate(); break;
            case "updates.robot.start": await StartAwayUpdateAsync(); break;
            case "updates.robot.close": CloseAwayUpdate(); break;
            case "setting.checkUpdates": settings.CheckForUpdates = B("value"); settings.Save(); Publish(); break;
            case "setting.startWithWindows": SetStartWithWindows(B("value")); break;
            case "link": OpenLink(S("to")); break;
        }
    }

    void OpenLink(string to)
    {
        // only the project's own pages; the page never hands over a free address
        var url = to switch
        {
            "guides" => H_Updater.Enabled ? $"https://github.com/{H_Updater.Repo}/tree/main/Documentation" : null,
            "problem" => H_Updater.Enabled ? $"https://github.com/{H_Updater.Repo}/issues" : null,
            "release" => latest?.PageUrl,
            "github" => H_Updater.Enabled ? $"https://github.com/{H_Updater.Repo}" : null,
            "discord" => "https://hworksinteractive.com/discordinvite",
            "email" => $"mailto:support@hworksinteractive.com?subject=H%20Better%20Bot%20{H_Updater.Installed}",
            "developer" => "https://developer.android.com/studio/debug/dev-options",
            // the formatting tool for a stick Windows can't format as FAT32
            "rufus" => "https://rufus.ie/",
            _ => null,
        };
        if (url != null) H_Window.OpenOutside(url);
    }

    public void SetStartWithWindows(bool on)
    {
        try { H_StartWithWindows.Set(on); }
        catch (Exception e) when (e is UnauthorizedAccessException or System.Security.SecurityException or IOException) { }
        RefreshChrome();
        Publish();
    }

    /// <summary>Sends the whole state to the app's pages.</summary>
    void Publish()
    {
        if (!form.WebViewsReady) return;
        var snapshot = new
        {
            page,
            hasRobot = robot != null && reachable,
            app = new
            {
                version = H_Updater.Installed,
                checkUpdates = settings.CheckForUpdates,
                startWithWindows = H_StartWithWindows.IsOn,
                updatesEnabled = H_Updater.Enabled,
            },
            find = new
            {
                running = searching,
                progress = searchProgress,
                done = searched,
                devRobot = options.Robot != null,
                robots = FoundRows(),
                error = findError,
                confirm = confirm == null ? null : new
                {
                    name = confirm.Name.Length > 0 ? confirm.Name : DefaultTitle,
                    home = H_Endpoint.Origin(confirm.Home),
                    relay = confirm.Relay != null ? confirm.Relay.Base.AbsoluteUri.TrimEnd('/') : null,
                },
            },
            password = new
            {
                name = Title,
                address = robot != null ? H_Endpoint.Origin(robot.Home) : "",
                error = passwordError,
                waitSeconds = robot?.WaitSeconds ?? 0,
                busy = signingIn,
            },
            unreachable = new { text = UnreachableText(), other = lost == H_Route.OtherRobot, notOurs = lost == H_Route.NotOurs },
            phones = PhonesSnapshot(),
            setup = SetupSnapshot(),
            usb = UsbSnapshot(),
            updates = UpdatesSnapshot(),
        };
        form.PostState(JsonSerializer.Serialize(snapshot, PageJson));
        TellRobotPage();
    }

    /// <summary>The robots of the last search, for Find and Set up robot.</summary>
    IEnumerable<object> FoundRows() => found.Select(f => new
    {
        address = f.Address,
        title = IsOurs(f) && settings.RobotName is { Length: > 0 } own ? own : DefaultTitle,
        line = (IsOurs(f) ? "Your robot · " : "") + $"H Better Bot {f.Version}",
    });

    string StateLine()
    {
        if (robot == null) return "";
        if (!reachable) return lost == H_Route.OtherRobot ? "Not your robot" : "Can't be reached";
        if (robot.Token == null) return "Not signed in";
        if (state == null) return "Connecting";
        return $"{state.Words} · {state.Battery}%";
    }

    /// <summary>The window's bar and the tray follow the robot's state.</summary>
    void RefreshChrome()
    {
        var line = StateLine();
        var signedIn = reachable && robot?.Token != null;
        form.SetRobot(robot != null ? Title : "H Better Bot", line, H_Colors.ForState(state, signedIn), robot != null, signedIn);
        // the robot's version comes with its route: a robot update may show or go away here
        RefreshUpdateStrip();
        RefreshTray(line);
        Publish();
    }
}
