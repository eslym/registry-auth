<script lang="ts">
    import { onMount } from 'svelte';

    import laravel from '../../images/laravel.svg';
    import sky from '../../images/sky.webp';

    interface Props {
        laravelVersion: string;
    }

    let { laravelVersion }: Props = $props();
    let canvas: HTMLCanvasElement;
    let rendering = $state(false);

    const docs = 'https://laravel.com/go/docs';

    onMount(() => {
        let stop: (() => void) | undefined;
        let cancelled = false;

        import('../welcome/terrain')
            .then(({ renderTerrain }) => renderTerrain(canvas))
            .then((dispose) => {
                if (cancelled) return dispose();
                stop = dispose;
                rendering = true;
            })
            .catch(() => undefined);

        return () => {
            cancelled = true;
            stop?.();
        };
    });
</script>

<div class="relative flex min-h-screen flex-col items-center justify-center overflow-hidden bg-white text-[#706f6c]">
    {#if !rendering}
        <div class="absolute inset-0 bg-cover bg-top bg-no-repeat opacity-20" style:background-image="url({sky})"></div>
    {/if}
    <canvas bind:this={canvas} aria-hidden="true" class="pointer-events-none absolute inset-0 size-full"></canvas>

    <footer class="absolute inset-x-0 bottom-6 flex items-center justify-center gap-4">
        <img src={laravel} alt="Laravel" title={`Laravel for Go v${laravelVersion}`} class="h-6 w-auto opacity-65" />
        <a
            href={docs}
            target="_blank"
            rel="noreferrer"
            class="font-medium text-zinc-450 underline decoration-zinc-500/30 underline-offset-4 transition hover:decoration-zinc-500 text-[11px]"
        >Documentation</a>
    </footer>
</div>
