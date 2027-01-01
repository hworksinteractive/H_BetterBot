using System.Text.RegularExpressions;

namespace H_BetterBot;

/// <summary>The Phones page: install or update the phone app on every phone this PC sees, over USB or Wi-Fi.</summary>
public sealed partial class H_App
{
    sealed class PhoneRow(H_Phone phone)
    {
        public H_Phone Phone { get; set; } = phone;
        public string? Version { get; set; }
        public bool Checked { get; set; }
        /// <summary>What the app is doing with this phone right now, in the page's words.</summary>
        public string? Doing { get; set; }
        public bool Busy => Doing != null;
        public string? Error { get; set; }
        public DateTimeOffset DoneUntil { get; set; }
    }

    readonly System.Windows.Forms.Timer phonesTimer = new() { Interval = 3000 };
    H_PhoneTools? phoneTools;
    readonly Dictionary<string, PhoneRow> phoneRows = [];
    bool toolsDownloading;
    double toolsProgress;
    string? phonesError;
    bool phonesWired;
    bool wifiTried;
    bool firstInstallDone;
    bool paired;
    bool pairing;
    string? pairError;
    // a line above the list: bringing forgotten phones back, or why one didn't come back
    string? phonesNote;
    bool phonesNoteBusy;
    Task<string>? gettingPhoneApp;

    H_PhoneTools Tools => phoneTools ??= new H_PhoneTools(settings.AdbPort);

    void OpenPhones()
    {
        if (!phonesWired)
        {
            phonesWired = true;
            phonesTimer.Tick += async (_, _) =>
            {
                if (page != H_Page.Phones || !form.Visible) phonesTimer.Stop();
                else await RefreshPhonesAsync();
            };
        }
        phonesError = null;
        if (H_PhoneTools.Ready)
        {
            phonesTimer.Start();
            _ = RefreshPhonesAsync();
        }
    }

    async Task DownloadPhoneToolsAsync()
    {
        if (toolsDownloading) return;
        toolsDownloading = true;
        phonesError = null;
        Publish();
        try
        {
            await H_PhoneTools.DownloadAsync(new H_PageProgress(p =>
            {
                toolsProgress = p;
                Publish();
            }));
            phonesTimer.Start();
        }
        catch (Exception e) when (e is HttpRequestException or IOException or InvalidDataException or TaskCanceledException or UnauthorizedAccessException)
        {
            phonesError = "The download from Google didn't finish. Check the internet connection and try again.";
        }
        finally
        {
            toolsDownloading = false;
        }
        Publish();
        if (H_PhoneTools.Ready) await RefreshPhonesAsync();
    }

    bool refreshing;

    async Task RefreshPhonesAsync()
    {
        if (refreshing || !H_PhoneTools.Ready) return;
        refreshing = true;
        try
        {
            if (!wifiTried)
            {
                // phones paired over Wi-Fi before; adb usually finds them by itself, this covers the rest
                wifiTried = true;
                foreach (var address in settings.WifiPhones.ToList()) await Tools.ConnectAsync(address);
            }
            var phones = (await Tools.PhonesAsync()).Where(p => !settings.HiddenPhones.Contains(p.Id)).ToList();
            var had = phoneRows.Keys.ToHashSet();
            if (!phonesNoteBusy && phones.Any(p => !had.Contains(p.Id))) phonesNote = null;
            foreach (var gone in phoneRows.Keys.Except(phones.Select(p => p.Id)).ToList())
                if (!phoneRows[gone].Busy) phoneRows.Remove(gone);
            foreach (var p in phones)
            {
                if (!phoneRows.TryGetValue(p.Id, out var row)) phoneRows[p.Id] = row = new PhoneRow(p);
                row.Phone = p;
                if (p.Ready && !row.Checked && !row.Busy)
                {
                    row.Version = await Tools.InstalledVersionAsync(p.Serial);
                    row.Checked = true;
                }
            }
            phonesError = null;
        }
        catch (H_PhoneException e)
        {
            phonesError = e.Message;
        }
        finally
        {
            refreshing = false;
        }
        if (options.Apk == null) await ReleaseAsync();
        Publish();
    }

    /// <summary>The version of the phone app this PC can install: the latest release's (or --apk's); null = none.</summary>
    string? PhoneAppVersion =>
        options.Apk != null ? Regex.Match(Path.GetFileName(options.Apk), @"H_BetterBot-(.+)\.apk$") is { Success: true } m ? m.Groups[1].Value : "0.0.0"
        : latest != null && latest.Assets.ContainsKey(H_Updater.PhoneAsset(latest.Version)) ? latest.Version : null;

    bool PhoneAppIsNewer(PhoneRow row) => row.Version != null && PhoneAppVersion is { } offered && H_Updater.IsNewer(offered, row.Version);

    /// <summary>Why no phone gets an Install button; null when there is an app to install, or while GitHub is still asked.</summary>
    string? NoPhoneApp => PhoneAppVersion != null ? null
        : !H_Updater.Enabled ? "The phone app download isn't set up in this build yet."
        : releaseProblem ?? (latest != null ? "The newest release has no phone app in it." : null);

    /// <summary>The phone app's file: downloaded once and checked against the signed checksums, also when it was there already.</summary>
    async Task<string> PhoneAppAsync(H_Release release)
    {
        // Update all, or a second Install meanwhile: one download for all of them
        if (gettingPhoneApp is not { IsCompleted: false }) gettingPhoneApp = GetAsync();
        return await gettingPhoneApp;

        async Task<string> GetAsync() =>
            await H_Updater.DownloadAsync(release, H_Updater.PhoneAsset(release.Version), await H_Updater.VerifiedSumsAsync(release));
    }

    async Task InstallOnPhoneAsync(string id)
    {
        if (!phoneRows.TryGetValue(id, out var row) || PhoneAction(row) == null) return;
        var serial = row.Phone.Serial;
        var file = options.Apk;
        row.Doing = file == null ? "Downloading the app…" : "Installing…";
        row.Error = null;
        Publish();
        try
        {
            file ??= await PhoneAppAsync(latest!);
            row.Doing = "Installing…";
            Publish();
            var wasInstalled = row.Version != null;
            await Tools.InstallAsync(serial, file);
            row.Version = await Tools.InstalledVersionAsync(serial);
            row.DoneUntil = DateTimeOffset.Now.AddSeconds(3);
            if (!wasInstalled) firstInstallDone = true;
            _ = Task.Delay(3200).ContinueWith(t => ui.Post(s => Publish(), null));
        }
        catch (InvalidDataException)
        {
            row.Error = "The download did not pass our check and was thrown away. Nothing was installed.";
        }
        catch (Exception e) when (e is HttpRequestException or TaskCanceledException)
        {
            row.Error = "The download stopped. Check the internet connection and try again.";
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            row.Error = "The download couldn't be saved. Check that this PC has free space, then try again.";
        }
        catch (H_PhoneException e)
        {
            row.Error = e.Message;
        }
        finally
        {
            row.Doing = null;
        }
        Publish();
    }

    async Task UpdateAllPhonesAsync()
    {
        foreach (var row in phoneRows.Values.ToList())
            if (PhoneAction(row) == "update") await InstallOnPhoneAsync(row.Phone.Id);
    }

    async Task PairPhoneAsync(string address, string code)
    {
        if (pairing) return;
        address = address.Trim();
        code = code.Trim();
        if (!Regex.IsMatch(address, @"^[0-9A-Za-z.\-\[\]:]+:\d{2,5}$") || !Regex.IsMatch(code, @"^\d{6}$"))
        {
            pairError = "Type the address with its port (like 192.168.1.30:37099) and the 6-digit code from the phone.";
            Publish();
            return;
        }
        pairing = true;
        pairError = null;
        Publish();
        try
        {
            await Tools.PairAsync(address, code);
            paired = true;
        }
        catch (H_PhoneException e)
        {
            pairError = e.Message;
        }
        finally
        {
            pairing = false;
        }
        Publish();
        if (paired) await ShowForgottenPhonesAsync(asked: false);
        await RefreshPhonesAsync();
    }

    async Task ConnectPhoneAsync(string address)
    {
        address = address.Trim();
        if (!Regex.IsMatch(address, @"^[0-9A-Za-z.\-\[\]:]+:\d{2,5}$"))
        {
            pairError = "Type the address with its port, as the Wireless debugging screen shows it.";
            Publish();
            return;
        }
        pairing = true;
        Publish();
        bool ok;
        try { ok = await Tools.ConnectAsync(address); }
        catch (H_PhoneException) { ok = false; }
        finally { pairing = false; }
        if (ok)
        {
            if (!settings.WifiPhones.Contains(address)) settings.WifiPhones.Add(address);
            settings.Save();
            pairError = null;
        }
        else
        {
            pairError = "The phone didn't answer at that address. Check that Wireless debugging is still on.";
        }
        Publish();
        if (ok) await ShowForgottenPhonesAsync(asked: false);
        await RefreshPhonesAsync();
    }

    /// <summary>Add a phone was opened: a pairing from last time doesn't count for this one.</summary>
    void AddPhoneOpened()
    {
        paired = false;
        pairError = null;
        if (!phonesNoteBusy) phonesNote = null;
        Publish();
    }

    /// <summary>
    /// Forget, for a Wi-Fi phone: out of the list and its links dropped. It stays paired on the phone, so adb may find it
    /// again by itself; the list keeps it out until the user shows forgotten phones again or adds a phone. Its typed
    /// addresses are set aside, not deleted, so showing it again can connect it again.
    /// </summary>
    async Task ForgetPhoneAsync(string id)
    {
        if (!phoneRows.TryGetValue(id, out var row) || row.Busy || !row.Phone.Wifi) return;
        phoneRows.Remove(id);
        if (!settings.HiddenPhones.Contains(id)) settings.HiddenPhones.Add(id);
        var addresses = row.Phone.Links.Where(l => H_PhoneTools.IsWifiLink(l) && !l.Contains("._adb-tls-connect.")).ToList();
        settings.WifiPhones.RemoveAll(addresses.Contains);
        settings.ForgottenAddresses.AddRange(addresses.Except(settings.ForgottenAddresses));
        phonesNote = null;
        settings.Save();
        Publish();
        try { await Tools.DisconnectAsync(row.Phone.Links.Where(H_PhoneTools.IsWifiLink)); }
        catch (H_PhoneException) { }
        await RefreshPhonesAsync();
    }

    /// <summary>
    /// Forgotten phones back in the list, their set-aside addresses connected again. [asked]: the user chose Show it
    /// again (not a pairing), so the page says it's connecting, and names a phone that can't be reached right now.
    /// </summary>
    async Task ShowForgottenPhonesAsync(bool asked)
    {
        if (settings.HiddenPhones.Count == 0) return;
        var hidden = settings.HiddenPhones.ToList();
        var addresses = settings.ForgottenAddresses.ToList();
        settings.HiddenPhones.Clear();
        settings.ForgottenAddresses.Clear();
        settings.WifiPhones.AddRange(addresses.Except(settings.WifiPhones));
        settings.Save();
        phonesNote = asked ? (hidden.Count == 1 ? "Connecting the forgotten phone again…" : "Connecting the forgotten phones again…") : null;
        phonesNoteBusy = asked;
        Publish();
        foreach (var address in addresses)
        {
            try { await Tools.ConnectAsync(address); }
            catch (H_PhoneException) { }
        }
        // the timer's refresh may be reading the list right now; this one has to see the reconnected phones
        while (refreshing) await Task.Delay(100);
        await RefreshPhonesAsync();
        phonesNoteBusy = false;
        var missing = hidden.Count(id => !phoneRows.ContainsKey(id));
        phonesNote = !asked || missing == 0 ? null
            : missing > 1 ? $"{missing} forgotten phones aren't connected right now. Choose Add a phone to connect them again."
            : (hidden.Count == 1 ? "The forgotten phone" : "1 forgotten phone") + " isn't connected right now. Choose Add a phone to connect it again.";
        Publish();
    }

    /// <summary>The connect code lives on the robot's System page; the window shows it there.</summary>
    void ShowConnectCode()
    {
        if (robot == null || !reachable) return;
        ShowPage(H_Page.Robot);
        form.ShowRobotPath("system");
    }

    string? PhoneAction(PhoneRow row)
    {
        if (!row.Phone.Ready || !row.Checked || row.Busy || PhoneAppVersion == null) return null;
        if (row.Version == null) return "install";
        return PhoneAppIsNewer(row) ? "update" : null;
    }

    object PhonesSnapshot()
    {
        var now = DateTimeOffset.Now;
        return new
        {
            toolsReady = H_PhoneTools.Ready,
            downloading = toolsDownloading,
            progress = toolsProgress,
            error = phonesError,
            noApp = NoPhoneApp,
            firstInstallDone,
            canShowCode = robot != null && reachable && !robot.ViaRelay,
            paired,
            pairing,
            pairError,
            forgotten = settings.HiddenPhones.Count,
            headsets = H_PhoneTools.Ready ? Tools.HeadsetsLeftOut : 0,
            note = phonesNote,
            noteBusy = phonesNoteBusy,
            canUpdateAll = phoneRows.Values.Count(r => PhoneAction(r) == "update") > 1,
            phones = phoneRows.Values.OrderBy(PhoneTitle).ThenBy(r => r.Phone.Id).Select(r => new
            {
                id = r.Phone.Id,
                model = PhoneTitle(r),
                // two phones with the same name (two of one model, never renamed) are told apart by the end of their serial number
                how = (r.Phone.Wifi ? "Wi-Fi" : "USB") + (phoneRows.Values.Count(o => PhoneTitle(o) == PhoneTitle(r)) > 1 && r.Phone.Id.Length > 4 ? $" · serial …{r.Phone.Id[^4..]}" : ""),
                ready = r.Phone.Ready,
                canForget = r.Phone.Wifi && !r.Busy,
                line = PhoneLine(r, now),
                action = PhoneAction(r),
                busy = r.Busy,
                upToDate = r.Version != null && PhoneAppVersion != null && !PhoneAppIsNewer(r),
                error = r.Error,
            }),
        };
    }

    /// <summary>The name set on the phone (Settings > About phone), else its model.</summary>
    static string PhoneTitle(PhoneRow r) => r.Phone.Name.Length > 0 ? r.Phone.Name : r.Phone.Model;

    string PhoneLine(PhoneRow r, DateTimeOffset now)
    {
        if (r.Doing != null) return r.Doing;
        if (r.DoneUntil > now) return "Installed";
        return r.Phone.State switch
        {
            "unauthorized" => "Waiting: tap \"Allow\" on the phone",
            "offline" => "Connecting…",
            "device" when !r.Checked => "Looking…",
            "device" when r.Version == null => "The app is not installed",
            "device" when PhoneAppIsNewer(r) => $"H Better Bot {r.Version} · {PhoneAppVersion} is available",
            "device" when PhoneAppVersion != null => $"Up to date ({r.Version})",
            "device" => $"H Better Bot {r.Version}",
            _ => "Not ready",
        };
    }
}
