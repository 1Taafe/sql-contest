package plagiarism

import "testing"

func TestCompare(t *testing.T) {
	orig := `SELECT e.name, d.title FROM employees e JOIN departments d ON d.id = e.dept_id WHERE e.salary > 1000 ORDER BY e.name`
	reformatted := "select e.name,d.title -- copy\nfrom employees e\n  join departments d on d.id=e.dept_id\nwhere e.salary > 5000\norder by e.name;"
	renamed := `SELECT x.name, y.title FROM employees x JOIN departments y ON y.id = x.dept_id WHERE x.salary > 1000 ORDER BY x.name`
	other := `SELECT d.title, count(*) FROM departments d LEFT JOIN employees e ON e.dept_id = d.id GROUP BY d.title HAVING count(*) > 3`

	if text, str := Compare(New(orig), New(reformatted)); text != 1 || str != 1 {
		t.Errorf("reformatted copy: text %.2f, structure %.2f", text, str)
	}
	if text, str := Compare(New(orig), New(renamed)); str != 1 || text > 0.9 {
		t.Errorf("renamed aliases: text %.2f, structure %.2f", text, str)
	}
	if text, str := Compare(New(orig), New(other)); text > 0.4 || str > 0.6 {
		t.Errorf("different queries: text %.2f, structure %.2f", text, str)
	}
}
