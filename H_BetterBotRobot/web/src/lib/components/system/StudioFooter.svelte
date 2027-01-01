<script lang="ts">
	import discord from '$lib/brand/discord.png';
	import email from '$lib/brand/email.png';
	import github from '$lib/brand/github.png';
	import studio from '$lib/brand/studio_footer.png';

	// the studio's sign and the three ways to reach us, as at the end of both apps
	const LINKS = [
		{ name: 'Discord', image: discord, href: 'https://hworksinteractive.com/discordinvite', about: 'Join our Discord' },
		{ name: 'GitHub', image: github, href: 'https://github.com/hworksinteractive/H_BetterBot', about: 'H Better Bot on GitHub' },
		{ name: 'Email', image: email, href: 'mailto:support@hworksinteractive.com?subject=H%20Better%20Bot', about: 'support@hworksinteractive.com' }
	];
</script>

<section class="border-t pt-8 pb-2 text-center" aria-label="H Software">
	<img src={studio} alt="H Software, brand of H Works Interactive" class="mx-auto mb-6 w-[min(290px,80%)]" />
	<p class="mb-2 text-sm font-semibold">Need help or have a suggestion?</p>
	<div class="flex justify-center">
		{#each LINKS as l (l.name)}
			<a
				href={l.href}
				target="_blank"
				rel="noreferrer"
				title={l.about}
				class="text-muted-foreground hover:text-foreground hover:bg-accent flex w-[92px] flex-col items-center gap-1 rounded-lg py-2.5 text-xs transition-colors"
			>
				<img src={l.image} alt="" class="size-[34px]" />{l.name}
			</a>
		{/each}
	</div>
</section>
