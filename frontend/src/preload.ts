// Shared route loaders: lazy routes use them and pages can warm the next
// screen's code before the user clicks.
export const loadContestPage = () => import('./pages/Contest')
