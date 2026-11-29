package session

func (w *Work) AutoFindings(project string) bool {
	return w.load().Projects[project].Findings
}

func (w *Work) SetAutoFindings(path string, on bool) (bool, error) {
	r, err := w.repoByPath(path)
	if err != nil {
		return false, err
	}
	changed := false
	err = w.change(func(st *WorkState) error {
		p := st.Projects[r.Name]
		changed = p.Findings != on
		p.Findings = on
		st.Projects[r.Name] = p
		return nil
	})
	return changed, err
}
