using System.Diagnostics;
using System.Management;
using System.Runtime.InteropServices;
using System.Text.Json;

namespace H_BetterBot;

public enum H_UsbStep { Start, Stick, Robot, Wait, Password, Done }

/// <summary>Letting Windows go of the stick. Out: it did. Held: something has it open. Cannot: this device has no Eject.</summary>
public enum H_EjectState { Trying, Out, Held, Cannot }

/// <summary>
/// Install on a new robot: the first install from a USB stick, for a robot that still runs SwitchBot's own software.
/// Before you start (the risk, what you need), the stick (found, erased and filled by the app; or formatted by the user,
/// checked by the app and then only filled), on the robot (what to do by hand: it goes on only once the stick is out again), the
/// install (the app waits for the robot, then sets its first password). The stick installs H Better Bot itself, the version of this app.
/// </summary>
public sealed partial class H_App
{
    static readonly string[] UsbLineTexts = ["Windows' permission", "Erase the stick", "Copy the install file", "Check the copy"];
    static readonly H_StickStep[] UsbLineSteps = [H_StickStep.Permission, H_StickStep.Erase, H_StickStep.Copy, H_StickStep.Check];
    static readonly string[] UsbCopyTexts = ["Copy the install file", "Check the copy"];
    static readonly H_StickStep[] UsbCopySteps = [H_StickStep.Copy, H_StickStep.Check];

    readonly System.Windows.Forms.Timer usbTimer = new() { Interval = 2000 };
    bool usbWired;
    H_UsbStep usbStep = H_UsbStep.Start;
    List<H_Stick> sticks = [];
    bool sticksListed;
    bool usbListing;
    string? usbListError;
    string? usbPicked;
    H_StickStep? usbPrepare;    // null = nothing started on this stick
    H_StickStep? usbFailedAt;
    string? usbZip;             // the install file on this PC (UsbZipAsync)
    string? usbError;
    DateTimeOffset usbSince;
    DateTimeOffset usbLastScan;
    bool usbScanning;
    H_RobotClient? usbClient;
    string? usbPassword;
    bool usbRemember = true;
    string? usbPasswordError;
    bool usbPasswordTaken;
    string? usbTypedError;
    bool usbBusy;
    string? usbVersion;         // what the installed robot runs: H Better Bot's version, null when it isn't ours
    bool usbManual;             // the user formats the stick; the app checks it and only copies the file
    H_Stick? usbDone;           // the stick as it was prepared: the page keeps showing it once it's out
    H_EjectState? usbEject;
    DateTimeOffset usbEjectedAt;

    void OpenUsb()
    {
        if (!usbWired)
        {
            usbWired = true;
            usbTimer.Tick += async (_, _) => await UsbTickAsync();
        }
        usbTimer.Start();
        if (usbStep == H_UsbStep.Stick) _ = ListSticksAsync();
    }

    const string NoUsbZip = "This build of the app carries no robot install file. Install the app from an H Better Bot release.";

    /// <summary>
    /// The install file sticks get: the one this app carries (the robot program and page of its own release), written to
    /// the app's folder once, so the copy and the elevated erase can read it. --usb-zip names another one (tests).
    /// </summary>
    async Task<string> UsbZipAsync()
    {
        if (usbZip != null) return usbZip;
        var path = options.UsbZip ?? await Task.Run(() =>
        {
            var carried = H_UsbStick.CarriedZip() ?? throw new H_StickException(NoUsbZip);
            var file = Path.Combine(Directory.CreateDirectory(Path.Combine(H_AppSettings.Folder, "stick")).FullName, H_UsbStick.ZipName);
            if (!File.Exists(file) || !File.ReadAllBytes(file).AsSpan().SequenceEqual(carried)) File.WriteAllBytes(file, carried);
            return file;
        });
        await Task.Run(() => H_UsbStick.Use(path));
        return usbZip = path;
    }

    /// <summary>Where the stick's files are, for this app: its drive, or the stand-in's folder. Null without a drive letter.</summary>
    string? StickRoot(H_Stick stick) => options.UsbStandIn ?? (stick.Letters.Length > 0 ? stick.Letters[0] + @":\" : null);

    /// <summary>Lists the sticks while that step is on screen; looks for the robot while it installs, also from the tray.</summary>
    async Task UsbTickAsync()
    {
        var looking = usbStep == H_UsbStep.Wait;
        // an install nobody comes back to: after half an hour the network is asked again only once the page is open
        if (page != H_Page.Usb && (!looking || DateTimeOffset.Now - usbSince > TimeSpan.FromMinutes(30))) usbTimer.Stop();
        else if (usbStep == H_UsbStep.Stick && form.Visible && usbPrepare is null or H_StickStep.Done) await ListSticksAsync();
        else if (looking && DateTimeOffset.Now - usbLastScan > TimeSpan.FromSeconds(6)) await LookForNewRobotAsync();
    }

    void UsbGo(H_UsbStep step)
    {
        usbStep = step;
        usbError = null;
        usbTypedError = null;
        if (step == H_UsbStep.Wait) usbSince = usbLastScan = DateTimeOffset.Now;
        if (step == H_UsbStep.Stick) _ = ListSticksAsync();
        // on its way to the robot: a stick that was ready before still has to be let go of
        if (step == H_UsbStep.Robot && usbEject != H_EjectState.Out && sticks.FirstOrDefault(s => s.Key == usbPicked) is { } stick)
        {
            usbDone = stick;
            _ = EjectStickAsync();
        }
        usbTimer.Start();
        Publish();
    }

    void UsbAccept(bool accepted)
    {
        if (accepted && usbStep == H_UsbStep.Start) UsbGo(H_UsbStep.Stick);
    }

    async Task ListSticksAsync()
    {
        // not while Windows is asked to let go of the stick: reading it now would hold it and make Windows refuse
        if (usbListing || usbEject == H_EjectState.Trying) return;
        usbListing = true;
        try
        {
            // known first, so a stick prepared before shows as ready
            try { await UsbZipAsync(); }
            catch (H_StickException) { }
            // --usb-stand-in-eject gone: the stand-in vanishes once ejected, as a real stick does
            sticks = options.UsbStandIn != null ? options.UsbStandInEject == "gone" && usbEject == H_EjectState.Out ? [] : [H_UsbStandIn.Stick(options.UsbStandIn, options.UsbStandInFormat)]
                : await Task.Run(H_UsbStick.List);
            usbListError = null;
        }
        catch (Exception e) when (e is ManagementException or COMException or UnauthorizedAccessException or IOException)
        {
            usbListError = "Windows didn't list the USB sticks. Try again in a moment.";
        }
        finally
        {
            usbListing = false;
        }
        sticksListed = true;
        // a stick taken out is no longer chosen, unless it was just prepared (taking it out is the next thing to do)
        if (usbPicked != null && usbPrepare != H_StickStep.Done && sticks.All(s => s.Key != usbPicked)) usbPicked = null;
        // the ejected stick plugged in here again: it's no longer "safe to take out"
        if (options.UsbStandIn == null && usbEject == H_EjectState.Out && DateTimeOffset.Now - usbEjectedAt > TimeSpan.FromSeconds(5) && sticks.Any(s => s.Key == usbPicked)) usbEject = null;
        Publish();
    }

    void PickStick(string key)
    {
        if (usbPrepare is null or H_StickStep.Done && usbEject != H_EjectState.Trying && sticks.Any(s => s.Key == key))
        {
            usbPicked = key;
            usbPrepare = null;
            usbDone = null;
            usbEject = null;
            usbFailedAt = null;
            usbError = null;
        }
        Publish();
    }

    /// <summary>Opens the stick in Explorer, so its files can be copied off before it's erased.</summary>
    void OpenStick(string key)
    {
        if (sticks.FirstOrDefault(s => s.Key == key) is { } stick && StickRoot(stick) is { } root)
            Process.Start(new ProcessStartInfo("explorer.exe", $"\"{root}\"") { UseShellExecute = true });
    }

    /// <summary>
    /// Erase and prepare: Windows' permission, the erase, the copy of the install file and its check. Only after the user
    /// ticked that their files are copied off.
    /// </summary>
    async Task PrepareStickAsync(string key, bool backedUp)
    {
        if (sticks.FirstOrDefault(s => s.Key == key) is not { Problem: null } stick || !backedUp || usbManual) return;
        await FillStickAsync(stick, H_StickStep.Permission, "The stick couldn't be prepared. Try again, or try another stick.", async zip =>
        {
            if (options.UsbStandIn != null)
            {
                await H_UsbStandIn.PrepareAsync(options.UsbStandIn, zip, options.UsbStandInRefuse, options.UsbStandInFail, StickStep);
                return stick;
            }
            var letter = await H_StickEraser.PrepareAsync(stick, zip, options.UsbLabel ?? stick.Label, Path.Combine(H_AppSettings.Folder, "stick-result.txt"), StickStep);
            return stick with { Letters = [letter] };
        });
    }

    /// <summary>
    /// Copy only, for a stick the user formatted: no Windows permission, nothing erased. Only for a stick that fits the
    /// robot already (MBR, one FAT32 partition, nothing else on it); the page says what to fix otherwise.
    /// </summary>
    async Task CopyToStickAsync(string key)
    {
        if (sticks.FirstOrDefault(s => s.Key == key) is not { Problem: null, FitsTheRobot: true } stick || !usbManual) return;
        await FillStickAsync(stick, H_StickStep.Copy, "The install file couldn't be copied to the stick. Check that it's still plugged in and not write-protected, then try again.", async zip =>
        {
            if (options.UsbStandIn != null) await H_UsbStandIn.CopyAsync(options.UsbStandIn, zip, options.UsbStandInFail, StickStep);
            else await H_UsbStick.CopyAsync(StickRoot(stick)!, zip, StickStep);
            return stick;
        });
    }

    /// <summary>
    /// Runs [fill] with the install file, each of its steps shown as it happens, then lets Windows go of the stick it
    /// returns. [failed] is what the page says when reading or writing went wrong.
    /// </summary>
    async Task FillStickAsync(H_Stick stick, H_StickStep first, string failed, Func<string, Task<H_Stick>> fill)
    {
        if (usbPrepare != null) return;
        usbPicked = stick.Key;
        usbDone = null;
        usbEject = null;
        usbError = null;
        usbFailedAt = null;
        StickStep(first);
        try
        {
            usbDone = await fill(await UsbZipAsync());
            usbPrepare = H_StickStep.Done;
            _ = EjectStickAsync();
        }
        catch (H_StickException e)
        {
            UsbPrepareFailed(e.Message);
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            UsbPrepareFailed(failed);
        }
        Publish();
        await ListSticksAsync();
    }

    void StickStep(H_StickStep step)
    {
        usbPrepare = step;
        Publish();
    }

    /// <summary>Switches between the app preparing the stick and the user formatting it (the app then only copies the file).</summary>
    void UsbManual(bool on)
    {
        if (usbPrepare is null or H_StickStep.Done)
        {
            usbManual = on;
            usbPrepare = null;
            usbError = null;
            usbFailedAt = null;
        }
        Publish();
    }

    void UsbPrepareFailed(string message)
    {
        // Windows' refusal is no failure of a step: the list goes back to where it was before
        usbFailedAt = usbPrepare == H_StickStep.Permission ? null : usbPrepare;
        usbPrepare = null;
        usbError = message;
    }

    /// <summary>
    /// While it installs: the robot answers once the install is done, with no password yet. The network is asked every
    /// few seconds.
    /// </summary>
    async Task LookForNewRobotAsync()
    {
        if (usbScanning) return;
        usbScanning = true;
        usbLastScan = DateTimeOffset.Now;
        List<H_FoundRobot> robots;
        try { robots = await FindRobotsAsync(); }
        finally { usbScanning = false; }
        // one with a password may be any robot of this home; when it is the new one, its address can be typed
        var answered = usbStep == H_UsbStep.Wait ? robots.FirstOrDefault(r => r.NeedsPassword) : null;
        if (answered != null) UsbRobotAnswers(answered);
        else Publish();
    }

    /// <summary>The robot of this install answers at [r]: on to its password, or to the end when it has one.</summary>
    void UsbRobotAnswers(H_FoundRobot r)
    {
        usbClient = new H_RobotClient(new Uri(r.Address), null);
        usbVersion = r.Version;
        usbPassword = null;
        usbPasswordError = null;
        usbPasswordTaken = false;
        // typed by hand, and it has a password already (set from a phone or a browser meanwhile): nothing to choose
        UsbGo(r.NeedsPassword ? H_UsbStep.Password : H_UsbStep.Done);
    }

    /// <summary>The robot's address typed by hand, when the search doesn't find it.</summary>
    async Task UsbTypedAsync(string text)
    {
        Uri target;
        try { target = H_Endpoint.Parse(text); }
        catch (FormatException e)
        {
            usbTypedError = e.Message;
            Publish();
            return;
        }
        var r = await H_RobotFinder.ProbeAsync(target);
        if (usbStep != H_UsbStep.Wait) return; // the search found it meanwhile
        if (r != null)
        {
            UsbRobotAnswers(r);
            return;
        }
        usbTypedError = $"Nothing answered at {H_Endpoint.Origin(target)} yet. The install may still be running: give it a few more minutes.";
        Publish();
    }

    async Task UsbSetPasswordAsync(string pass, string again, bool remember)
    {
        if (usbClient is not { } client || usbBusy) return;
        usbPasswordTaken = false;
        usbPasswordError = NewPasswordProblem(pass, again);
        if (usbPasswordError == null)
        {
            usbBusy = true;
            Publish();
            (usbPasswordError, usbPasswordTaken) = await client.SetupPasswordAsync(pass);
            usbBusy = false;
            if (usbPasswordError == null)
            {
                usbPassword = pass;
                usbRemember = remember;
                KeepPassword(client.Home, pass, remember);
                UsbGo(H_UsbStep.Done);
                return;
            }
        }
        Publish();
    }

    /// <summary>Opens the page of the robot just installed, signed in with the password chosen here.</summary>
    async Task UsbOpenRobotAsync()
    {
        if (usbClient is not { } client) return;
        var password = usbPassword;
        usbPassword = null;
        await OpenSetUpRobotAsync(client, password, usbRemember);
    }

    /// <summary>
    /// Once the stick is ready, Windows lets go of it: nothing more lands on it and it's safe to pull. Its own folders go
    /// first. A virus scanner still looking at the new file holds the stick for a moment, so Windows is asked a few times
    /// before the page says it's held.
    /// </summary>
    async Task EjectStickAsync()
    {
        if (usbDone is not { } stick || usbEject == H_EjectState.Trying) return;
        usbEject = H_EjectState.Trying;
        Publish();
        var result = H_EjectState.Cannot;
        try
        {
            if (StickRoot(stick) is { } root) await Task.Run(() => H_UsbStick.TidyForRobot(root));
            if (options.UsbStandIn != null) result = options.UsbStandInEject == "veto" ? H_EjectState.Held : H_EjectState.Out;
            else if (!options.UsbNoEject)
                for (var i = 0; i < 5 && (result = await Task.Run(() => H_UsbStick.Eject(stick))) == H_EjectState.Held; i++) await Task.Delay(1500);
        }
        finally
        {
            usbEject = result;
            usbEjectedAt = DateTimeOffset.Now;
        }
        Publish();
        await ListSticksAsync();
    }

    void UsbRestart()
    {
        usbPicked = null;
        usbDone = null;
        usbEject = null;
        usbPrepare = null;
        usbFailedAt = null;
        usbManual = false;
        usbClient = null;
        usbPassword = null;
        usbVersion = null;
        UsbGo(H_UsbStep.Start);
    }

    static string SizeText(long bytes) =>
        bytes >= 1L << 30 ? FormattableString.Invariant($"{bytes / (double)(1L << 30):0.#} GB") : bytes >= 1L << 20 ? $"{bytes / (double)(1L << 20):0} MB" : $"{Math.Max(1, bytes >> 10)} KB";

    /// <summary>The page's word for a step, "" when there is none.</summary>
    static string Word<T>(T? step) where T : struct, Enum => step is { } s ? JsonNamingPolicy.CamelCase.ConvertName(s.ToString()) : "";

    object UsbSnapshot()
    {
        var steps = usbManual ? UsbCopySteps : UsbLineSteps;
        var at = usbPrepare is { } now ? Array.IndexOf(steps, now) : -1;
        var failed = usbFailedAt is { } broken ? Array.IndexOf(steps, broken) : -1;
        return new
        {
            step = usbStep,
            standIn = options.UsbStandIn != null,
            listed = sticksListed,
            listError = usbListError,
            sticks = sticks.Select(s => new
            {
                id = s.Key,
                name = s.Name,
                size = SizeText(s.Size),
                where = string.Join(" ", s.Letters.Select(l => l + ":")),
                label = s.Label,
                used = s.Parts == 0 ? "Not formatted" : s.Letters.Length == 0 ? "No drive letter" : s.Empty ? "Empty" : $"{SizeText(s.Used)} used",
                empty = s.Empty,
                ready = s.Ready,
                problem = s.Problem,
                // a USB hard drive is listed too: past this size the page asks to make sure it's the stick
                big = s.Size > 256L << 30,
                // what the robot needs, for formatting it by hand
                mbr = s.Style == "MBR",
                style = s.Style,
                parts = s.Parts,
                letter = s.Letters.Length > 0,
                fat32 = s.Format == "FAT32",
                format = s.Format,
                clean = s.Clean,
                extra = s.Extra.Take(5).ToArray(),
                extraMore = Math.Max(0, s.Extra.Length - 5),
                fits = s.FitsTheRobot,
                // Windows' own Format offers FAT32 only up to 32 GB
                explorerCan = s.Style == "MBR" && s.Parts == 1 && s.Letters.Length == 1 && s.PartSize <= 32L << 30,
                partSize = SizeText(s.PartSize),
            }),
            picked = usbPicked,
            done = usbDone is { } done && usbPrepare == H_StickStep.Done ? new { id = done.Key, name = done.Name, size = SizeText(done.Size) } : null,
            eject = Word(usbEject),
            prepare = Word(usbPrepare),
            error = usbError,
            manual = usbManual,
            lines = (usbManual ? UsbCopyTexts : UsbLineTexts).Select((t, i) => new
            {
                text = t,
                state = i == failed ? H_Line.Fail : usbPrepare == H_StickStep.Done || i < at || i < failed ? H_Line.Done : i == at ? H_Line.Now : H_Line.Wait,
            }),
            waitSeconds = (int)(DateTimeOffset.Now - usbSince).TotalSeconds,
            robot = usbClient != null ? H_Endpoint.Origin(usbClient.Home) : null,
            passwordError = usbPasswordError,
            passwordTaken = usbPasswordTaken,
            typedError = usbTypedError,
            busy = usbBusy,
            version = usbVersion,
            appVersion = H_Updater.Installed,
        };
    }
}
